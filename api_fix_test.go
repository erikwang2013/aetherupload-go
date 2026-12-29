package aetherupload

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigReturnsDeepCopy(t *testing.T) {
	svc, _ := newSvc(t, func(c *Config) {
		c.MiddlewarePreprocess = []Middleware{func(next http.Handler) http.Handler { return next }}
		c.ExtraMimeTypes = map[string]string{"foo": "application/x-foo"}
	})
	cfg := svc.Config()

	g := cfg.Groups["file"]
	g.ResourceExtensions[0] = "hacked"
	cfg.Groups["file"] = g
	cfg.Groups["new"] = GroupConfig{GroupDir: "new"}
	cfg.ForbiddenExtensions[0] = "hacked"
	cfg.ExtraMimeTypes["foo"] = "hacked"
	cfg.ExtraMimeTypes["new"] = "hacked"
	cfg.MiddlewarePreprocess[0] = nil

	fresh := svc.Config()
	if fresh.Groups["file"].ResourceExtensions[0] == "hacked" {
		t.Fatal("Groups slice mutation leaked into Service")
	}
	if _, ok := fresh.Groups["new"]; ok {
		t.Fatal("Groups map mutation leaked into Service")
	}
	if fresh.ForbiddenExtensions[0] == "hacked" {
		t.Fatal("ForbiddenExtensions mutation leaked into Service")
	}
	if fresh.ExtraMimeTypes["foo"] != "application/x-foo" || fresh.ExtraMimeTypes["new"] != "" {
		t.Fatalf("ExtraMimeTypes mutation leaked: %v", fresh.ExtraMimeTypes)
	}
	if fresh.MiddlewarePreprocess[0] == nil {
		t.Fatal("Middleware slice mutation leaked into Service")
	}
}

func TestMountRouteValidation(t *testing.T) {
	svc, _ := newSvc(t, nil)
	if err := svc.Mount(http.NewServeMux()); err != nil {
		t.Fatalf("valid config: %v", err)
	}

	dup, _ := newSvc(t, func(c *Config) {
		c.RoutePreprocess = "/dup"
		c.RouteUploading = "/dup"
	})
	if err := dup.Mount(http.NewServeMux()); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("duplicate routes err = %v", err)
	}
	rec := httptest.NewRecorder()
	dup.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/aetherupload/preprocess", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "conflicts") {
		t.Fatalf("Handler with invalid config: status=%d body=%q", rec.Code, rec.Body.String())
	}

	bad, _ := newSvc(t, func(c *Config) { c.RouteDisplay = "/bad{route" })
	if err := bad.Mount(http.NewServeMux()); err == nil || !strings.Contains(err.Error(), "route_display") {
		t.Fatalf("invalid route err = %v", err)
	}
}

func TestAssetHandlerDirectoryRequestsReturn404(t *testing.T) {
	handler := AssetHandler()
	for _, path := range []string{"/vendor/aetherupload/js/", "/vendor/aetherupload/js/pet-expressions/"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 404 {
			t.Fatalf("%s status = %d, want 404", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/vendor/aetherupload/js/aetherupload-core.js", nil))
	if rec.Code != 200 || rec.Body.Len() == 0 {
		t.Fatalf("file request status=%d len=%d", rec.Code, rec.Body.Len())
	}
}

func utf16le(s string) []byte {
	out := make([]byte, 0, len(s)*2)
	for i := 0; i < len(s); i++ {
		out = append(out, s[i], 0)
	}
	return out
}

func TestDetectOleMime(t *testing.T) {
	dir := t.TempDir()
	oleSig := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	cases := []struct {
		name string
		mark string
		want string
	}{
		{"word", "WordDocument", "application/msword"},
		{"excel", "Workbook", "application/vnd.ms-excel"},
		{"ppt", "PowerPoint Document", "application/vnd.ms-powerpoint"},
		{"unknown", "", "application/x-ole-storage"},
	}
	for _, tc := range cases {
		data := append([]byte{}, oleSig...)
		if tc.mark != "" {
			data = append(data, utf16le(tc.mark)...)
		}
		p := filepath.Join(dir, tc.name+".bin")
		if err := os.WriteFile(p, data, 0644); err != nil {
			t.Fatal(err)
		}
		got, err := detectMimeFile(p)
		if err != nil || got != tc.want {
			t.Fatalf("%s: got %q err=%v want %q", tc.name, got, err, tc.want)
		}
	}
}
