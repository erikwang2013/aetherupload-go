package aetherupload

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeResourceFile(t *testing.T, svc *Service, rootDir, groupDir, subDir, name string, content []byte) string {
	t.Helper()
	dir := filepath.Join(svc.BasePath(), rootDir, groupDir, subDir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDisplayReturnsFileWithNosniff(t *testing.T) {
	svc, _ := newSvc(t, nil)
	writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, "abc.gif", []byte("GIF89a"))
	rec := httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.gif")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.String() != "GIF89a" {
		t.Fatalf("body = %q", rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	if rec.Header().Get("Content-Disposition") != "" {
		t.Fatalf("unexpected disposition %q", rec.Header().Get("Content-Disposition"))
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/gif") {
		t.Fatalf("content-type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestDisplayForcesDownloadForInlineBlockedExtensions(t *testing.T) {
	for _, name := range []string{"abc.svg", "x.js", "page.html", "a.htm", "b.xml"} {
		svc, _ := newSvc(t, nil)
		writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, name, []byte("content"))
		rec := httptest.NewRecorder()
		svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202608_"+name)
		if rec.Code != 200 {
			t.Fatalf("%s status = %d", name, rec.Code)
		}
		cd := rec.Header().Get("Content-Disposition")
		if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, name) {
			t.Fatalf("%s disposition = %q", name, cd)
		}
	}
}

func TestDisplayFailuresReturn404(t *testing.T) {
	svc, _ := newSvc(t, nil)
	writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, "abc.gif", []byte("GIF89a"))
	cases := []string{"garbage", "file_202608_nope.gif", "nope_202608_abc.gif", "file__abc.gif", "file_.._abc.gif"}
	for _, uri := range cases {
		rec := httptest.NewRecorder()
		svc.Display(rec, httptest.NewRequest("GET", "/", nil), uri)
		if rec.Code != 404 || rec.Body.String() != "display fail" {
			t.Fatalf("%s: status=%d body=%q", uri, rec.Code, rec.Body.String())
		}
	}
}

func TestDownloadReturnsAttachmentWithNewName(t *testing.T) {
	svc, _ := newSvc(t, nil)
	writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, "abc.gif", []byte("GIF89a"))
	rec := httptest.NewRecorder()
	svc.Download(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.gif", "newname")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, `filename="newname.gif"`) {
		t.Fatalf("disposition = %q", cd)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
}

func TestDownloadWithoutNewNameKeepsExtension(t *testing.T) {
	svc, _ := newSvc(t, nil)
	writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, "abc.gif", []byte("GIF89a"))
	rec := httptest.NewRecorder()
	svc.Download(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.gif", "")
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, `filename=".gif"`) {
		t.Fatalf("disposition = %q", cd)
	}
}

func TestDownloadSanitizesCRLFInNewName(t *testing.T) {
	svc, _ := newSvc(t, nil)
	writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, "abc.gif", []byte("GIF89a"))
	rec := httptest.NewRecorder()
	svc.Download(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.gif", "evil\r\nX-Injected: yes")
	cd := rec.Header().Get("Content-Disposition")
	if strings.ContainsAny(cd, "\r\n") {
		t.Fatalf("header injection: %q", cd)
	}
	if !strings.Contains(cd, ".gif") {
		t.Fatalf("extension lost: %q", cd)
	}
	if rec.Header().Get("X-Injected") != "" {
		t.Fatal("injected header present")
	}
}

func TestDownloadMissingFileReturns404(t *testing.T) {
	svc, _ := newSvc(t, nil)
	writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, "abc.gif", []byte("GIF89a"))
	rec := httptest.NewRecorder()
	svc.Download(rec, httptest.NewRequest("GET", "/", nil), "file_202608_nope.gif", "newname")
	if rec.Code != 404 || rec.Body.String() != "download fail" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestXAccelRedirectHeaders(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) { c.XAccelRedirect = true })
	writeResourceFile(t, svc, testRootDir, testGroupDir, "202609", "abc.gif", []byte("GIF89a"))
	writeResourceFile(t, svc, testRootDir, testGroupDir, "202609", "abc.svg", []byte("<svg/>"))

	rec := httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202609_abc.gif")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("X-Accel-Redirect"); got != "/internal-aetherupload/file/202609/abc.gif" {
		t.Fatalf("x-accel = %q", got)
	}
	if rec.Header().Get("Content-Disposition") != "" {
		t.Fatal("gif must not be forced to attachment")
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}

	rec = httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202609_abc.svg")
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="abc.svg"` {
		t.Fatalf("svg disposition = %q", got)
	}

	rec = httptest.NewRecorder()
	svc.Download(rec, httptest.NewRequest("GET", "/", nil), "file_202609_abc.gif", "newname")
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="newname.gif"` {
		t.Fatalf("download disposition = %q", got)
	}
	if got := rec.Header().Get("X-Accel-Redirect"); got != "/internal-aetherupload/file/202609/abc.gif" {
		t.Fatalf("download x-accel = %q", got)
	}
}

func TestXAccelRedirectStaysRootDirRelativeAndRejectsCRLFUri(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) {
		c.XAccelRedirect = true
		c.RootDir = "custom/uploads"
	})
	writeResourceFile(t, svc, "custom/uploads", testGroupDir, "202609", "abc.gif", []byte("GIF89a"))
	rec := httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202609_abc.gif")
	got := rec.Header().Get("X-Accel-Redirect")
	if got != "/internal-aetherupload/file/202609/abc.gif" || strings.Contains(got, "custom/uploads") {
		t.Fatalf("x-accel = %q", got)
	}
	rec = httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202609_abc.gif\r\nX-Injected: yes")
	if rec.Code != 404 || rec.Header().Get("X-Accel-Redirect") != "" {
		t.Fatalf("status=%d x-accel=%q", rec.Code, rec.Header().Get("X-Accel-Redirect"))
	}
}

type fakeStorage struct {
	urlParams map[string]string
	urlValue  string
	exists    bool
}

func (f *fakeStorage) Publish(localPath, groupDir, groupSubDir, name string) error { return nil }
func (f *fakeStorage) Exists(groupDir, groupSubDir, name string) (bool, error) {
	return f.exists, nil
}
func (f *fakeStorage) Delete(groupDir, groupSubDir, name string) error { return nil }
func (f *fakeStorage) URL(groupDir, groupSubDir, name string, responseParams map[string]string) (string, bool) {
	f.urlParams = responseParams
	return f.urlValue, true
}

func TestDisplayAndDownloadRedirectToPresignedURL(t *testing.T) {
	fake := &fakeStorage{urlValue: "https://s3.example.com/b/file/202608/abc.gif?sig=1", exists: true}
	svc, _ := newSvc(t, func(c *Config) { c.StorageOverride = fake })

	rec := httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.gif")
	if rec.Code != 302 {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("Location") != fake.urlValue {
		t.Fatalf("location = %q", rec.Header().Get("Location"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	if len(fake.urlParams) != 0 {
		t.Fatalf("gif must not pass disposition params: %v", fake.urlParams)
	}

	rec = httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.svg")
	if cd := fake.urlParams["response-content-disposition"]; !strings.Contains(cd, "attachment") || !strings.Contains(cd, "abc.svg") {
		t.Fatalf("svg params = %v", fake.urlParams)
	}

	rec = httptest.NewRecorder()
	svc.Download(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.gif", "renamed")
	if cd := fake.urlParams["response-content-disposition"]; !strings.Contains(cd, `filename="renamed.gif"`) {
		t.Fatalf("download params = %v", fake.urlParams)
	}
}

func TestDisplayMissingWhenStorageSaysMissing(t *testing.T) {
	fake := &fakeStorage{urlValue: "https://x", exists: false}
	svc, _ := newSvc(t, func(c *Config) { c.StorageOverride = fake })
	rec := httptest.NewRecorder()
	svc.Display(rec, httptest.NewRequest("GET", "/", nil), "file_202608_abc.gif")
	if rec.Code != 404 {
		t.Fatalf("status = %d", rec.Code)
	}
}
