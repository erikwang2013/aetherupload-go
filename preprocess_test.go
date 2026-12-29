package aetherupload

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ---------- preprocess ----------

func TestPreprocessRejectsMissingParameters(t *testing.T) {
	svc, _ := newSvc(t, nil)
	res := svc.doPreprocess(preprocessReq(map[string]string{"resource_name": ""}))
	assertError(t, res.Error, "en", "invalid_resource_params")
}

func TestPreprocessRejectsMissingResourceHash(t *testing.T) {
	svc, _ := newSvc(t, nil)
	res := svc.doPreprocess(preprocessReq(nil, "resource_hash"))
	assertError(t, res.Error, "en", "invalid_resource_params")
}

func TestPreprocessCreatesPartAndHeaderFilesOnSuccess(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createUploadDirs(t, svc, "202608")
	res := svc.doPreprocess(preprocessReq(nil))
	assertOK(t, res.Error)
	if res.ChunkSize != 1000000 {
		t.Fatalf("chunkSize = %d", res.ChunkSize)
	}
	if res.GroupSubDir != time.Now().Format("200601") {
		t.Fatalf("groupSubDir = %q", res.GroupSubDir)
	}
	if res.ResourceTempBaseName == "" || res.ResourceExt != "gif" {
		t.Fatalf("unexpected fields: %#v", res)
	}
	part := partPath(svc, res.GroupSubDir, res.ResourceTempBaseName, "gif")
	header := headerPath(svc, res.ResourceTempBaseName)
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("part missing: %v", err)
	}
	data, err := os.ReadFile(header)
	if err != nil || string(data) != "0" {
		t.Fatalf("header content = %q, err=%v", data, err)
	}
}

func TestPreprocessRejectsSizesAndTypes(t *testing.T) {
	cases := []struct {
		field, value, key string
	}{
		{"resource_size", "104857601", "invalid_resource_size"},
		{"resource_size", "00", "invalid_resource_size"},
		{"resource_size", "-1", "invalid_resource_size"},
		{"resource_name", "a.php", "invalid_resource_type"},
		{"resource_name", "a.xyz", "invalid_resource_type"},
	}
	for _, c := range cases {
		svc, _ := newSvc(t, nil)
		createUploadDirs(t, svc, "202608")
		res := svc.doPreprocess(preprocessReq(map[string]string{c.field: c.value}))
		assertError(t, res.Error, "en", c.key)
	}
}

func TestPreprocessUnknownGroupMapsToInvalidOperation(t *testing.T) {
	svc, _ := newSvc(t, nil)
	res := svc.doPreprocess(preprocessReq(map[string]string{"group": "nope"}))
	assertError(t, res.Error, "en", "invalid_operation")
}

func TestPreprocessUnderscoreGroupIsRejected(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createUploadDirs(t, svc, "202608")
	res := svc.doPreprocess(preprocessReq(map[string]string{"group": "bad_name"}))
	assertError(t, res.Error, "en", "invalid_operation")
}

func TestPreprocessInstantCompletionReturnsSavedPathWithoutCreatingFiles(t *testing.T) {
	svc, mem := newSvc(t, func(c *Config) { c.InstantCompletion = true })
	createUploadDirs(t, svc, "202608")
	mem.SetHashField(LegacyRedisHashKey, "file_abc123", "file_202608_old.gif")

	res := svc.doPreprocess(preprocessReq(map[string]string{"resource_hash": "abc123"}))
	assertOK(t, res.Error)
	if res.SavedPath != "file_202608_old.gif" {
		t.Fatalf("savedPath = %q", res.SavedPath)
	}
	if _, err := os.Stat(filepath.Join(svc.BasePath(), svc.Config().RootDir, testGroupDir, "202608")); err == nil {
		// directory was created by helper, but no files should be added
		entries, _ := os.ReadDir(filepath.Join(svc.BasePath(), svc.Config().RootDir, testGroupDir, "202608"))
		if len(entries) != 0 {
			t.Fatalf("unexpected files created: %v", entries)
		}
	}
}

func TestPreprocessMissingGroupDirFails(t *testing.T) {
	svc, _ := newSvc(t, nil)
	// rootDir exists but group dir does not -> non-recursive mkdir fails
	root := filepath.Join(svc.BasePath(), svc.Config().RootDir)
	if err := os.MkdirAll(filepath.Join(root, "_header"), 0755); err != nil {
		t.Fatal(err)
	}
	res := svc.doPreprocess(preprocessReq(nil))
	assertError(t, res.Error, "en", "create_subfolder_fail")
}

func TestPreprocessLocaleZh(t *testing.T) {
	svc, _ := newSvc(t, nil)
	createUploadDirs(t, svc, "202608")
	res := svc.doPreprocess(preprocessReq(map[string]string{"resource_name": "a.php", "locale": "zh"}))
	assertError(t, res.Error, "zh", "invalid_resource_type")
}

// ---------- saveChunk ----------
