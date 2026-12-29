package aetherupload

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListGroupsCreatesDirsAndLists(t *testing.T) {
	svc, _ := newSvc(t, nil)
	var buf bytes.Buffer
	if code := svc.ListGroups(&buf); code != 0 {
		t.Fatalf("code=%d out=%s", code, buf.String())
	}
	root := filepath.Join(svc.BasePath(), testRootDir)
	for _, p := range []string{root, filepath.Join(root, "_header"), filepath.Join(root, "file")} {
		if !isDir(p) {
			t.Fatalf("%s not created", p)
		}
	}
	out := buf.String()
	if !strings.Contains(out, "Root directory") || !strings.Contains(out, "Group-Directory List:") ||
		!strings.Contains(out, "file - "+filepath.Join(root, "file")) {
		t.Fatalf("out = %s", out)
	}

	// second call must not recreate anything
	buf.Reset()
	if code := svc.ListGroups(&buf); code != 0 {
		t.Fatalf("second code=%d", code)
	}
	if strings.Contains(buf.String(), "has been created") {
		t.Fatalf("second call recreated dirs: %s", buf.String())
	}
}

func TestListGroupsWarnsOnUnderscoreGroup(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) {
		c.Groups = map[string]GroupConfig{
			"file":      {GroupDir: "file", ResourceMaxsize: 100, ResourceExtensions: []string{"gif"}},
			"bad_group": {GroupDir: "bad", ResourceMaxsize: 100, ResourceExtensions: []string{"gif"}},
		}
	})
	var buf bytes.Buffer
	if code := svc.ListGroups(&buf); code != 0 {
		t.Fatalf("code=%d", code)
	}
	out := buf.String()
	if !strings.Contains(out, `Invalid group name "bad_group"`) {
		t.Fatalf("out = %s", out)
	}
	if !strings.Contains(out, "file - ") {
		t.Fatalf("valid group missing: %s", out)
	}
}

func TestBuildRedisHashes(t *testing.T) {
	svc, mem := newSvc(t, nil)
	ensureGroupDirs(t, svc)
	dir := filepath.Join(svc.BasePath(), testRootDir, testGroupDir, "202608")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"aabbcc.gif", "ddeeff.gif", "ignored.part", ".DS_Store", "with space.gif"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// pre-existing records: stale prefixed key is cleared, unrelated key survives
	_ = RedisSavedPathSet(mem, "file_stale", "old", 60)
	_ = mem.SetEX("unrelated:key", 60, "keep-me")

	var buf bytes.Buffer
	if code := svc.BuildRedisHashes(&buf); code != 0 {
		t.Fatalf("code=%d out=%s", code, buf.String())
	}
	out := buf.String()
	if !strings.Contains(out, "2 items have been set in Redis.") || !strings.Contains(out, "Done.") {
		t.Fatalf("out = %s", out)
	}
	v, err := RedisSavedPathGet(mem, "file_aabbcc")
	if err != nil || v != "file_202608_aabbcc.gif" {
		t.Fatalf("aabbcc = %q err=%v", v, err)
	}
	if v, err := RedisSavedPathGet(mem, "file_ddeeff"); err != nil || v != "file_202608_ddeeff.gif" {
		t.Fatalf("ddeeff = %q err=%v", v, err)
	}
	if ok, _ := mem.Exists(RedisKeyPrefix + "file_stale"); ok {
		t.Fatal("stale prefixed key must be cleared")
	}
	if ok, _ := mem.Exists("unrelated:key"); !ok {
		t.Fatal("unrelated key must survive")
	}
	if ttl, _ := mem.TTL(RedisKeyPrefix + "file_aabbcc"); ttl != 604800 {
		t.Fatalf("ttl = %d", ttl)
	}
}

func TestBuildRedisHashesFailures(t *testing.T) {
	svc, _ := newSvc(t, nil)
	var buf bytes.Buffer
	if code := svc.BuildRedisHashes(&buf); code != 1 || !strings.Contains(buf.String(), "does not exist") {
		t.Fatalf("missing root: code=%d out=%s", code, buf.String())
	}
	svcNoRedis, _ := newSvc(t, func(c *Config) { c.Redis = nil })
	ensureGroupDirs(t, svcNoRedis)
	buf.Reset()
	if code := svcNoRedis.BuildRedisHashes(&buf); code != 1 {
		t.Fatalf("no redis: code=%d out=%s", code, buf.String())
	}
}

func TestCleanUpDirectory(t *testing.T) {
	svc, _ := newSvc(t, nil)
	ensureGroupDirs(t, svc)
	root := filepath.Join(svc.BasePath(), testRootDir)
	headerDir := filepath.Join(root, "_header")
	dir := filepath.Join(root, testGroupDir, "202608")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -3)
	fresh := time.Now()
	makeFile := func(path string, mtime time.Time) {
		if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	oldHeader := filepath.Join(headerDir, "oldheader")
	freshHeader := filepath.Join(headerDir, "freshheader")
	extHeader := filepath.Join(headerDir, "weird.txt")
	oldPart := filepath.Join(dir, "old.gif.part")
	freshPart := filepath.Join(dir, "fresh.gif.part")
	complete := filepath.Join(dir, "complete.gif")
	makeFile(oldHeader, old)
	makeFile(freshHeader, fresh)
	makeFile(extHeader, old)
	makeFile(oldPart, old)
	makeFile(freshPart, fresh)
	makeFile(complete, old)

	var buf bytes.Buffer
	if code := svc.CleanUpDirectory(&buf, 2); code != 0 {
		t.Fatalf("code=%d out=%s", code, buf.String())
	}
	out := buf.String()
	if !strings.Contains(out, "1 invalid headers have been deleted.") ||
		!strings.Contains(out, "1 invalid files have been deleted.") || !strings.Contains(out, "Done.") {
		t.Fatalf("out = %s", out)
	}
	if _, err := os.Stat(oldHeader); err == nil {
		t.Fatal("old header must be deleted")
	}
	if _, err := os.Stat(oldPart); err == nil {
		t.Fatal("old part must be deleted")
	}
	for _, p := range []string{freshHeader, extHeader, freshPart, complete} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s must remain", p)
		}
	}

	buf.Reset()
	if code := svc.CleanUpDirectory(&buf, 0); code != 1 || !strings.Contains(buf.String(), "invalid param 'days'") {
		t.Fatalf("days=0: code=%d out=%s", code, buf.String())
	}
}

func TestPublishCopiesAssetsWithoutOverwriting(t *testing.T) {
	svc, _ := newSvc(t, nil)
	var buf bytes.Buffer
	if code := svc.Publish(&buf); code != 0 {
		t.Fatalf("code=%d out=%s", code, buf.String())
	}
	dest := filepath.Join(svc.BasePath(), "public", "vendor", "aetherupload", "js")
	for _, name := range []string{"aetherupload-core.js", "aetherupload-all.js", "aetherupload-pet.svg"} {
		if fi, err := os.Stat(filepath.Join(dest, name)); err != nil || fi.Size() == 0 {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	if pi, err := os.Stat(filepath.Join(dest, "pet-expressions", "smile.svg")); err != nil || pi.Size() == 0 {
		t.Fatalf("pet expressions missing: %v", err)
	}
	if !strings.Contains(buf.String(), "assets") || !strings.Contains(buf.String(), "Done.") {
		t.Fatalf("out = %s", buf.String())
	}

	// existing file must not be overwritten
	custom := filepath.Join(dest, "aetherupload-core.js")
	if err := os.WriteFile(custom, []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if code := svc.Publish(&buf); code != 0 {
		t.Fatalf("second publish code=%d", code)
	}
	data, _ := os.ReadFile(custom)
	if string(data) != "custom" {
		t.Fatalf("existing file overwritten: %q", data)
	}
}

func TestAssetHandlerServesEmbeddedJS(t *testing.T) {
	handler := AssetHandler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/vendor/aetherupload/js/aetherupload-core.js", nil))
	if rec.Code != 200 || rec.Body.Len() == 0 {
		t.Fatalf("status=%d len=%d", rec.Code, rec.Body.Len())
	}
}
