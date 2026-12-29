package aetherupload

import (
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func preparePartExt(t *testing.T, svc *Service, ext string) {
	t.Helper()
	createUploadDirs(t, svc, testSubDir)
	if err := os.WriteFile(partPath(svc, testSubDir, testTempBase, ext), []byte{}, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(headerPath(svc, testTempBase), []byte("0"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestSaveChunkLaxModeDoesNotBindClientHash(t *testing.T) {
	svc, mem := newSvc(t, func(c *Config) {
		c.LaxMode = true
		c.InstantCompletion = true
	})
	content := gifContent()
	actualHash := md5Hex(content)
	victimHash := "0123456789abcdef0123456789abcdef"
	createPartAndHeader(t, svc, "0")

	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_hash": victimHash},
		nil, content, true))
	assertOK(t, res.Error)
	if res.SavedPath != "file_"+testSubDir+"_"+actualHash+".gif" {
		t.Fatalf("savedPath = %q", res.SavedPath)
	}
	if ok, _ := RedisSavedPathExists(mem, "file_"+victimHash); ok {
		t.Fatal("client-supplied hash must not be indexed in lax mode")
	}
	got, err := RedisSavedPathGet(mem, "file_"+actualHash)
	if err != nil || got != res.SavedPath {
		t.Fatalf("actual hash record = %q err=%v", got, err)
	}
}

func TestSaveChunkMimeDeclaredExtensionMismatch(t *testing.T) {
	pngHeader := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}

	rejectCases := []struct {
		name    string
		ext     string
		content []byte
	}{
		{"php text declared svg", "svg", []byte("<?php echo 1; ?>")},
		{"png declared gif", "gif", pngHeader},
		{"plain text declared gif", "gif", []byte("just some text")},
	}
	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newSvc(t, nil)
			preparePartExt(t, svc, tc.ext)
			res := svc.doSaveChunk(saveChunkReq(t,
				map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_ext": tc.ext, "resource_hash": md5Hex(tc.content)},
				nil, tc.content, true))
			assertError(t, res.Error, "en", "invalid_resource_type")
			if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, tc.ext)); err == nil {
				t.Fatal("part must be cleaned up")
			}
			if _, err := os.Stat(headerPath(svc, testTempBase)); err == nil {
				t.Fatal("header must be cleaned up")
			}
		})
	}

	acceptCases := []struct {
		name    string
		ext     string
		content []byte
	}{
		{"real svg", "svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)},
		{"text txt", "txt", []byte("hello plain text")},
	}
	for _, tc := range acceptCases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newSvc(t, nil)
			preparePartExt(t, svc, tc.ext)
			res := svc.doSaveChunk(saveChunkReq(t,
				map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_ext": tc.ext, "resource_hash": md5Hex(tc.content)},
				nil, tc.content, true))
			assertOK(t, res.Error)
			if !strings.HasSuffix(res.SavedPath, "."+tc.ext) {
				t.Fatalf("savedPath = %q", res.SavedPath)
			}
		})
	}
}

func TestPreprocessBodyTooLarge(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createUploadDirs(t, svc, time.Now().Format("200601"))
	req := preprocessReq(map[string]string{"resource_name": strings.Repeat("a", 2<<20) + ".gif"})
	rec := httptest.NewRecorder()
	svc.Preprocess(rec, req)
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["error"] != translate("en", "invalid_resource_params") {
		t.Fatalf("error = %#v", body["error"])
	}
	root := svc.BasePath() + "/" + svc.Config().RootDir
	headers, _ := os.ReadDir(root + "/_header")
	if len(headers) != 0 {
		t.Fatalf("no header files expected, got %d", len(headers))
	}
}

func TestSaveChunkBodyTooLarge(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	big := make([]byte, 3<<20) // default chunk_size (1MB) + 1MB overhead is exceeded
	req := saveChunkReq(t, nil, nil, big, true)
	rec := httptest.NewRecorder()
	svc.SaveChunk(rec, req)
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["error"] != translate("en", "upload_error") {
		t.Fatalf("error = %#v", body["error"])
	}
	data, err := os.ReadFile(partPath(svc, testSubDir, testTempBase, "gif"))
	if err != nil || len(data) != 0 {
		t.Fatalf("part must stay untouched: len=%d err=%v", len(data), err)
	}
	header, _ := os.ReadFile(headerPath(svc, testTempBase))
	if string(header) != "0" {
		t.Fatalf("header changed: %q", header)
	}
}

func TestSaveChunkConcurrentDuplicateChunks(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	content := []byte("GIF89a-chunk1")
	const workers = 12
	requests := make([]*http.Request, workers)
	for i := 0; i < workers; i++ {
		requests[i] = saveChunkReq(t,
			map[string]string{"chunk_index": "1", "chunk_total": "2"}, nil, content, true)
	}
	results := make([]uploadResult, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = svc.doSaveChunk(requests[i])
		}(i)
	}
	wg.Wait()
	for i, res := range results {
		assertOK(t, res.Error)
		if res.SavedPath != "" {
			t.Fatalf("worker %d unexpected savedPath %q", i, res.SavedPath)
		}
	}
	data, _ := os.ReadFile(partPath(svc, testSubDir, testTempBase, "gif"))
	if string(data) != string(content) {
		t.Fatalf("part corrupted: %q", data)
	}
	header, _ := os.ReadFile(headerPath(svc, testTempBase))
	if string(header) != "1" {
		t.Fatalf("header = %q", header)
	}
}

func TestNumericOverflowRejected(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	for _, overrides := range []map[string]string{
		{"chunk_index": "999999999999999999999999"},
		{"chunk_total": "999999999999999999999999"},
	} {
		res := svc.doSaveChunk(saveChunkReq(t, overrides, nil, nil, true))
		assertError(t, res.Error, "en", "invalid_resource_params")
	}
	createUploadDirs(t, svc, time.Now().Format("200601"))
	res := svc.doPreprocess(preprocessReq(map[string]string{"resource_size": "18446744073709551716"}))
	assertError(t, res.Error, "en", "invalid_resource_size")
	res = svc.doPreprocess(preprocessReq(map[string]string{"resource_size": "-99999999999999999999"}))
	assertError(t, res.Error, "en", "invalid_resource_size")
	if phpInt("18446744073709551716") != math.MaxInt64 {
		t.Fatalf("phpInt overflow = %d", phpInt("18446744073709551716"))
	}
	if phpInt("-99999999999999999999") != math.MinInt64 {
		t.Fatalf("phpInt overflow = %d", phpInt("-99999999999999999999"))
	}
}
