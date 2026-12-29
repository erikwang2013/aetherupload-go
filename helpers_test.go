package aetherupload

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

const (
	testRootDir  = "storage/app/aetherupload"
	testGroupDir = "file"
	testSubDir   = "202608"
	testTempBase = "tempabc123"
)

func newSvc(t *testing.T, mutate func(*Config)) (*Service, *MemoryRedis) {
	t.Helper()
	mem := NewMemoryRedis()
	cfg := Config{BasePath: t.TempDir(), Redis: mem}
	if mutate != nil {
		mutate(&cfg)
	}
	return New(cfg), mem
}

func ensureGroupDirs(t *testing.T, svc *Service) {
	t.Helper()
	var buf bytes.Buffer
	if code := svc.ListGroups(&buf); code != 0 {
		t.Fatalf("ListGroups failed: %s", buf.String())
	}
}

func createUploadDirs(t *testing.T, svc *Service, sub string) {
	t.Helper()
	root := filepath.Join(svc.BasePath(), svc.Config().RootDir)
	for _, p := range []string{filepath.Join(root, testGroupDir, sub), filepath.Join(root, "_header")} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
}

func preprocessReq(overrides map[string]string, remove ...string) *http.Request {
	fields := map[string]string{
		"resource_name": "a.gif",
		"resource_size": "100",
		"group":         "file",
		"resource_hash": "h",
		"locale":        "en",
	}
	for k, v := range overrides {
		fields[k] = v
	}
	for _, k := range remove {
		delete(fields, k)
	}
	vals := url.Values{}
	for k, v := range fields {
		vals.Set(k, v)
	}
	req := httptest.NewRequest(http.MethodPost, "/aetherupload/preprocess", bytes.NewBufferString(vals.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func saveChunkReq(t *testing.T, overrides map[string]string, remove []string, chunk []byte, withFile bool) *http.Request {
	t.Helper()
	fields := map[string]string{
		"chunk_total":            "1",
		"chunk_index":            "1",
		"resource_temp_basename": testTempBase,
		"resource_ext":           "gif",
		"group_subdir":           testSubDir,
		"group":                  "file",
		"resource_hash":          "h",
		"locale":                 "en",
	}
	for k, v := range overrides {
		fields[k] = v
	}
	for _, k := range remove {
		delete(fields, k)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if withFile {
		fw, err := mw.CreateFormFile("resource_chunk", "blob")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(chunk)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/aetherupload/uploading", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func gifContent() []byte {
	return []byte("GIF89a" +
		"\x01\x00\x01\x00" +
		"\x80\x00\x00" +
		"\x00\x00\x00\xff\xff\xff" +
		"\x21\xf9\x04\x00\x00\x00\x00\x00" +
		"\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00" +
		"\x02\x02\x44\x01\x00" +
		"\x3b")
}

func assertOK(t *testing.T, errVal any) {
	t.Helper()
	n, ok := errVal.(int)
	if !ok || n != 0 {
		t.Fatalf("expected success (error=0), got %#v", errVal)
	}
}

func assertError(t *testing.T, errVal any, locale, key string) {
	t.Helper()
	want := translate(locale, key)
	if errVal != want {
		t.Fatalf("expected error %q, got %#v", want, errVal)
	}
}

func partPath(svc *Service, sub, tempBase, ext string) string {
	return filepath.Join(svc.BasePath(), svc.Config().RootDir, testGroupDir, sub, tempBase+"."+ext+".part")
}

func headerPath(svc *Service, tempBase string) string {
	return filepath.Join(svc.BasePath(), svc.Config().RootDir, "_header", tempBase)
}

func createPartAndHeader(t *testing.T, svc *Service, chunkIndex string) {
	t.Helper()
	createUploadDirs(t, svc, testSubDir)
	if err := os.WriteFile(partPath(svc, testSubDir, testTempBase, "gif"), []byte{}, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(headerPath(svc, testTempBase), []byte(chunkIndex), 0644); err != nil {
		t.Fatal(err)
	}
}

func decodeJSONBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("invalid JSON %q: %v", body, err)
	}
	return out
}

func md5Hex(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

// SetHashField seeds a hash field (test helper for the legacy layout).
func (m *MemoryRedis) SetHashField(key, field, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hashes[key] == nil {
		m.hashes[key] = make(map[string]string)
	}
	m.hashes[key][field] = value
}

// TTL returns the configured TTL of a string key (test helper).
func (m *MemoryRedis) TTL(key string) (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.liveEntry(key)
	if !ok {
		return 0, false
	}
	return e.ttl, true
}
