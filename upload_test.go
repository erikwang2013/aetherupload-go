package aetherupload

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveChunkRejectsMissingParameters(t *testing.T) {
	svc, _ := newSvc(t, nil)
	res := svc.doSaveChunk(saveChunkReq(t, nil, []string{"chunk_index"}, nil, true))
	assertError(t, res.Error, "en", "invalid_resource_params")
}

func TestSaveChunkRejectsPathTraversalAndBadNumbers(t *testing.T) {
	cases := []map[string]string{
		{"group_subdir": ".."},
		{"resource_temp_basename": "a/b"},
		{"resource_ext": "gif/../php"},
		{"group_subdir": "2026_08"},
		{"chunk_total": "10001"},
		{"chunk_index": "abc"},
		{"chunk_total": "0"},
	}
	for _, overrides := range cases {
		svc, _ := newSvc(t, nil)
		res := svc.doSaveChunk(saveChunkReq(t, overrides, nil, nil, true))
		assertError(t, res.Error, "en", "invalid_resource_params")
	}
}

func TestSaveChunkUnknownGroupAndType(t *testing.T) {
	svc, _ := newSvc(t, nil)
	res := svc.doSaveChunk(saveChunkReq(t, map[string]string{"group": "nope"}, nil, nil, true))
	assertError(t, res.Error, "en", "invalid_operation")

	res = svc.doSaveChunk(saveChunkReq(t, map[string]string{"resource_ext": "xyz"}, nil, nil, true))
	assertError(t, res.Error, "en", "invalid_resource_type")
}

func TestSaveChunkHardRejectsExecutableExtensionWhenWhitelistEmpty(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) {
		c.Groups = map[string]GroupConfig{
			"file": {GroupDir: "file", ResourceMaxsize: 104857600, ResourceExtensions: []string{}},
		}
	})
	res := svc.doSaveChunk(saveChunkReq(t, map[string]string{"resource_ext": "phtml"}, nil, nil, true))
	assertError(t, res.Error, "en", "invalid_resource_type")
}

func TestSaveChunkRejectsWhenPartFileMissing(t *testing.T) {
	svc, _ := newSvc(t, nil)
	res := svc.doSaveChunk(saveChunkReq(t, nil, nil, nil, true))
	assertError(t, res.Error, "en", "invalid_operation")
}

func TestSaveChunkRejectsMissingChunkFileAndKeepsState(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t, nil, nil, nil, false))
	assertError(t, res.Error, "en", "upload_error")
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err != nil {
		t.Fatal("part must remain for resume")
	}
	if _, err := os.Stat(headerPath(svc, testTempBase)); err != nil {
		t.Fatal("header must remain for resume")
	}
}

func TestSaveChunkRejectsChunkExceedingMaxSize(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) {
		c.Groups = map[string]GroupConfig{
			"file": {GroupDir: "file", ResourceMaxsize: 5, ResourceExtensions: []string{"gif"}},
		}
	})
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t, nil, nil, []byte("1234567890"), true))
	assertError(t, res.Error, "en", "invalid_resource_size")
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err == nil {
		t.Fatal("part must be cleaned up")
	}
	if _, err := os.Stat(headerPath(svc, testTempBase)); err == nil {
		t.Fatal("header must be cleaned up")
	}
}

func TestSaveChunkEnforcesMaxSizeAcrossChunks(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) {
		c.Groups = map[string]GroupConfig{
			"file": {GroupDir: "file", ResourceMaxsize: 10, ResourceExtensions: []string{"gif"}},
		}
	})
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "3"},
		nil, []byte("12345"), true))
	assertOK(t, res.Error)
	data, _ := os.ReadFile(partPath(svc, testSubDir, testTempBase, "gif"))
	if string(data) != "12345" {
		t.Fatalf("part content = %q", data)
	}
	res = svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "2", "chunk_total": "3"},
		nil, []byte("123456"), true))
	assertError(t, res.Error, "en", "invalid_resource_size")
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err == nil {
		t.Fatal("part must be cleaned up")
	}
}

func TestSaveChunkRejectsMalformedResourceHash(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t, map[string]string{"resource_hash": "bad hash"}, nil, nil, true))
	assertError(t, res.Error, "en", "invalid_operation")
}

func TestSaveChunkDuplicateChunkIsIdempotent(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	content := []byte("GIF89a-part1")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "2"}, nil, content, true))
	assertOK(t, res.Error)
	data, _ := os.ReadFile(partPath(svc, testSubDir, testTempBase, "gif"))
	if !bytes.Equal(data, content) {
		t.Fatalf("part content = %q", data)
	}
	header, _ := os.ReadFile(headerPath(svc, testTempBase))
	if string(header) != "1" {
		t.Fatalf("header = %q", header)
	}
	res = svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "2"}, nil,
		append(append([]byte{}, content...), []byte("corrupted")...), true))
	assertOK(t, res.Error)
	data, _ = os.ReadFile(partPath(svc, testSubDir, testTempBase, "gif"))
	if !bytes.Equal(data, content) {
		t.Fatalf("duplicate chunk modified part: %q", data)
	}
}

func TestSaveChunkOutOfOrderChunkIsRejectedAndKeepsState(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "1")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "3", "chunk_total": "3"}, nil, []byte("GIF89a"), true))
	assertError(t, res.Error, "en", "upload_error")
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err != nil {
		t.Fatal("part must remain")
	}
	if _, err := os.Stat(headerPath(svc, testTempBase)); err != nil {
		t.Fatal("header must remain")
	}
}

func TestSaveChunkCompletesResourceAndRenamesToHashName(t *testing.T) {
	svc, _ := newSvc(t, nil)
	gif := gifContent()
	hash := md5Hex(gif)
	createPartAndHeader(t, svc, "0")

	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "2", "resource_hash": hash},
		nil, gif[:10], true))
	assertOK(t, res.Error)
	res = svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "2", "chunk_total": "2", "resource_hash": hash},
		nil, gif[10:], true))
	assertOK(t, res.Error)
	want := "file_" + testSubDir + "_" + hash + ".gif"
	if res.SavedPath != want {
		t.Fatalf("savedPath = %q", res.SavedPath)
	}
	part := partPath(svc, testSubDir, testTempBase, "gif")
	header := headerPath(svc, testTempBase)
	if _, err := os.Stat(part); err == nil {
		t.Fatal("part must be gone")
	}
	if _, err := os.Stat(header); err == nil {
		t.Fatal("header must be gone")
	}
	complete := filepath.Join(svc.BasePath(), svc.Config().RootDir, testGroupDir, testSubDir, hash+".gif")
	data, err := os.ReadFile(complete)
	if err != nil || !bytes.Equal(data, gif) {
		t.Fatalf("completed file mismatch: %v", err)
	}
}

func TestSaveChunkHashMismatchFailsAndCleansUp(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_hash": "deadbeef"},
		nil, gifContent(), true))
	assertError(t, res.Error, "en", "upload_error")
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err == nil {
		t.Fatal("part must be cleaned up")
	}
	if _, err := os.Stat(headerPath(svc, testTempBase)); err == nil {
		t.Fatal("header must be cleaned up")
	}
}

func TestSaveChunkMimeTypeMismatchFailsAndCleansUp(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createPartAndHeader(t, svc, "0")
	content := []byte("\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_hash": md5Hex(content)},
		nil, content, true))
	assertError(t, res.Error, "en", "invalid_resource_type")
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err == nil {
		t.Fatal("part must be cleaned up")
	}
}

func TestSaveChunkLaxModeSkipsHashCheck(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) { c.LaxMode = true })
	gif := gifContent()
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_hash": ""},
		nil, gif, true))
	assertOK(t, res.Error)
	if res.SavedPath != "file_"+testSubDir+"_"+md5Hex(gif)+".gif" {
		t.Fatalf("savedPath = %q", res.SavedPath)
	}
}

func TestSaveChunkInstantCompletionCleansPartAndIsIdempotent(t *testing.T) {
	svc, mem := newSvc(t, func(c *Config) { c.InstantCompletion = true })
	createPartAndHeader(t, svc, "0")
	mem.SetHashField(LegacyRedisHashKey, "file_hash", "file_202608_done.gif")

	res := svc.doSaveChunk(saveChunkReq(t, map[string]string{"resource_hash": "hash"}, nil, nil, true))
	assertOK(t, res.Error)
	if res.SavedPath != "file_202608_done.gif" {
		t.Fatalf("savedPath = %q", res.SavedPath)
	}
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err == nil {
		t.Fatal("part must be cleaned up")
	}
	if _, err := os.Stat(headerPath(svc, testTempBase)); err == nil {
		t.Fatal("header must be cleaned up")
	}
	res = svc.doSaveChunk(saveChunkReq(t, map[string]string{"resource_hash": "hash"}, nil, nil, true))
	assertOK(t, res.Error)
	if res.SavedPath != "file_202608_done.gif" {
		t.Fatalf("second call savedPath = %q", res.SavedPath)
	}
}

func TestSaveChunkCompletionWritesRedisAndFiresEvents(t *testing.T) {
	var events []string
	var payloads []any
	svc, mem := newSvc(t, func(c *Config) {
		c.InstantCompletion = true
		c.EventHandler = func(event string, payload any) {
			events = append(events, event)
			payloads = append(payloads, payload)
		}
		c.Groups = map[string]GroupConfig{
			"file": {
				GroupDir:                  "file",
				ResourceMaxsize:           104857600,
				ResourceExtensions:        []string{"gif"},
				EventBeforeUploadComplete: true,
				EventUploadComplete:       true,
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

	saved, err := RedisSavedPathGet(mem, "file_"+hash)
	if err != nil || saved != res.SavedPath {
		t.Fatalf("redis savedPath = %q, err=%v", saved, err)
	}
	if len(events) != 2 || events[0] != EventBeforeUploadComplete || events[1] != EventUploadComplete {
		t.Fatalf("events = %v", events)
	}
	if _, ok := payloads[0].(*PartialResource); !ok {
		t.Fatalf("before payload = %T", payloads[0])
	}
	if r, ok := payloads[1].(*Resource); !ok || r.Name != hash+".gif" {
		t.Fatalf("complete payload = %#v", payloads[1])
	}
}

func TestSaveChunkDeduplicatesSameHashTarget(t *testing.T) {
	svc, _ := newSvc(t, nil)
	gif := gifContent()
	hash := md5Hex(gif)
	createPartAndHeader(t, svc, "0")
	res := svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_hash": hash},
		nil, gif, true))
	assertOK(t, res.Error)

	// second upload of the same content: target already exists, temp must be discarded
	createPartAndHeader(t, svc, "0")
	res = svc.doSaveChunk(saveChunkReq(t,
		map[string]string{"chunk_index": "1", "chunk_total": "1", "resource_hash": hash},
		nil, gif, true))
	assertOK(t, res.Error)
	if _, err := os.Stat(partPath(svc, testSubDir, testTempBase, "gif")); err == nil {
		t.Fatal("duplicate temp must be deleted")
	}
}

func TestHTTPPreprocessAndUploadFlowEndToEnd(t *testing.T) {
	svc, _ := newSvc(t, nil)
	ensureGroupDirs(t, svc)
	handler := svc.Handler()

	req := preprocessReq(map[string]string{"locale": "en"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["error"] != float64(0) {
		t.Fatalf("preprocess body = %v", body)
	}
	tempBase := body["resourceTempBaseName"].(string)
	subDir := body["groupSubDir"].(string)
	gif := gifContent()
	hash := md5Hex(gif)

	uploadReq := saveChunkReq(t, map[string]string{
		"chunk_index":            "1",
		"chunk_total":            "1",
		"resource_temp_basename": tempBase,
		"group_subdir":           subDir,
		"resource_hash":          hash,
	}, nil, gif, true)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, uploadReq)
	body = decodeJSONBody(t, rec.Body.Bytes())
	if body["error"] != float64(0) {
		t.Fatalf("upload body = %v", body)
	}
	savedPath := body["savedPath"].(string)
	if !strings.HasSuffix(savedPath, "_"+hash+".gif") {
		t.Fatalf("savedPath = %q", savedPath)
	}

	// display
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/aetherupload/display/"+savedPath, nil))
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), gif) {
		t.Fatalf("display status=%d bodyLen=%d", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}

	// download with renamed file
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/aetherupload/download/"+savedPath+"/renamed", nil))
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "renamed.gif") {
		t.Fatalf("download status=%d cd=%q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
}

func TestHTTPMethodNotAllowed(t *testing.T) {
	svc, _ := newSvc(t, nil)
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/aetherupload/preprocess", nil))
	if rec.Code != 405 {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestHTTPMiddlewareRuns(t *testing.T) {
	hit := false
	svc, _ := newSvc(t, func(c *Config) {
		c.MiddlewarePreprocess = []Middleware{func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hit = true
				w.WriteHeader(403)
			})
		}}
	})
	ensureGroupDirs(t, svc)
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, preprocessReq(nil))
	if !hit || rec.Code != 403 {
		t.Fatalf("middleware hit=%v status=%d", hit, rec.Code)
	}
}
