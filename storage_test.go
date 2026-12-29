package aetherupload

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLocalStoragePublishDedupeDelete(t *testing.T) {
	base := t.TempDir()
	ls := &LocalStorage{BasePath: base, RootDir: "root"}
	dir := filepath.Join(base, "root", "g", "sub")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "tmp.part")
	if err := os.WriteFile(tmp, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ls.Publish(tmp, "g", "sub", "final.gif"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmp); err == nil {
		t.Fatal("temp must be moved")
	}
	if ok, _ := ls.Exists("g", "sub", "final.gif"); !ok {
		t.Fatal("final must exist")
	}
	if _, ok := ls.URL("g", "sub", "final.gif", nil); ok {
		t.Fatal("local URL must be false")
	}
	if err := ls.Delete("g", "sub", "final.gif"); err != nil {
		t.Fatal(err)
	}
	if err := ls.Delete("g", "sub", "final.gif"); err == nil {
		t.Fatal("deleting missing file must fail")
	}

	// dedupe: existing target wins, temp is discarded
	existing := filepath.Join(dir, "existing.gif")
	if err := os.WriteFile(existing, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	tmp2 := filepath.Join(dir, "tmp2.part")
	if err := os.WriteFile(tmp2, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ls.Publish(tmp2, "g", "sub", "existing.gif"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(existing)
	if string(data) != "old" {
		t.Fatalf("existing overwritten: %q", data)
	}
	if _, err := os.Stat(tmp2); err == nil {
		t.Fatal("temp must be discarded")
	}

	if err := ls.Publish(filepath.Join(dir, "missing.part"), "g", "sub", "x.gif"); err == nil {
		t.Fatal("publishing missing temp must fail")
	}
}

// stateful fake S3 for the end-to-end storage driver test
type statefulS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (f *statefulS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/b/")
	switch r.Method {
	case "HEAD":
		if _, ok := f.objects[key]; ok {
			w.WriteHeader(200)
		} else {
			w.WriteHeader(404)
		}
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.objects[key] = body
		w.WriteHeader(200)
	case "DELETE":
		delete(f.objects, key)
		w.WriteHeader(204)
	default:
		w.WriteHeader(404)
	}
}

func TestS3DriverEndToEnd(t *testing.T) {
	fake := &statefulS3{objects: map[string][]byte{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	svc, _ := newSvc(t, func(c *Config) {
		c.Storage = StorageConfig{
			Driver: "s3",
			S3: S3Config{
				Endpoint:           srv.URL,
				Region:             "us-east-1",
				Bucket:             "b",
				AccessKey:          sigTestAccess,
				SecretKey:          sigTestSecret,
				PathStyle:          BoolPtr(true),
				MultipartThreshold: 104857600,
				PayloadSigning:     "hash",
			},
		}
	})
	gif := gifContent()
	hash := md5Hex(gif)
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_hash": hash},
		nil, gif, true))
	assertOK(t, res.Error)
	savedPath := "file_" + testSubDir + "_" + hash + ".gif"
	if res.SavedPath != savedPath {
		t.Fatalf("savedPath = %q", res.SavedPath)
	}
	key := "file/" + testSubDir + "/" + hash + ".gif"
	data, ok := fake.objects[key]
	if !ok || string(data) != string(gif) {
		t.Fatalf("object missing/wrong at %q (objects=%v)", key, keysOf(fake.objects))
	}
	if _, ok := fake.objects["storage/app/aetherupload/"+key]; ok {
		t.Fatal("root_dir must not leak into the bucket key")
	}
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err == nil {
		t.Fatal("local part must be removed after S3 publish")
	}

	// display -> 302 presigned URL
	rec := httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), savedPath)
	if rec.Code != 302 {
		t.Fatalf("display status = %d body=%q", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, srv.URL+"/b/"+key) || !strings.Contains(loc, "X-Amz-Signature=") {
		t.Fatalf("location = %q", loc)
	}

	// download -> 302 presigned URL with disposition override
	rec = httptest.NewRecorder()
	svc.Download(rec, httptest.NewRequest("GET", "/", nil), savedPath, "renamed")
	loc = rec.Header().Get("Location")
	if !strings.Contains(loc, "response-content-disposition=") {
		t.Fatalf("download location = %q", loc)
	}

	// DeleteResource removes the object
	if !svc.DeleteResource(savedPath) {
		t.Fatal("DeleteResource failed")
	}
	if _, ok := fake.objects[key]; ok {
		t.Fatal("object must be deleted")
	}
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
