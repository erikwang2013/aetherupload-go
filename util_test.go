package aetherupload

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSavedPathEncodeDecode(t *testing.T) {
	if got := EncodeSavedPath("file", "201701", "abc.jpg"); got != "file_201701_abc.jpg" {
		t.Fatalf("encode = %q", got)
	}
	parts, err := DecodeSavedPath("file_201701_abc_def.jpg")
	if err != nil || parts.Group != "file" || parts.GroupSubDir != "201701" || parts.ResourceName != "abc_def.jpg" {
		t.Fatalf("decode = %#v err=%v", parts, err)
	}
	parts, err = DecodeSavedPath("file_2017.01_abc.jpg")
	if err != nil || parts.GroupSubDir != "2017.01" {
		t.Fatalf("dot segment: %#v err=%v", parts, err)
	}
	parts, err = DecodeSavedPath("my-group_2017-01_abc.jpg")
	if err != nil || parts.Group != "my-group" || parts.GroupSubDir != "2017-01" {
		t.Fatalf("dash segment: %#v err=%v", parts, err)
	}
	for _, bad := range []string{"file_201701", "file__abc.jpg", "file_.._abc.jpg", "file_2017/01_abc.jpg", "file_20%01_abc.jpg", "file_文件_abc.jpg"} {
		if _, err := DecodeSavedPath(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestUtilHelpers(t *testing.T) {
	name, err := GenerateTempName()
	if err != nil || len(name) != 16 || !IsSafePathComponent(name, false, 64) {
		t.Fatalf("GenerateTempName = %q err=%v", name, err)
	}
	now := time.Date(2026, 8, 9, 10, 11, 12, 0, time.UTC)
	cases := map[string]string{
		"year": "2026", "month": "202608", "date": "20260809", "const": "subdir", "other": "202608",
	}
	for rule, want := range cases {
		if got := GenerateSubDirName(rule, now); got != want {
			t.Fatalf("rule %s = %q, want %q", rule, got, want)
		}
	}
	if GetFileName("abc", "gif") != "abc.gif" {
		t.Fatal("GetFileName")
	}
	if ExtensionOf("a.GIF") != "GIF" || ExtensionOf("noext") != "" || ExtensionOf(".gif") != "gif" {
		t.Fatal("ExtensionOf")
	}
	if FilenameWithoutExtension("abc.gif") != "abc" || FilenameWithoutExtension("a.b.gif") != "a.b" {
		t.Fatal("FilenameWithoutExtension")
	}
	if IsSafePathComponent("", false, 0) || IsSafePathComponent("..", false, 0) || IsSafePathComponent("a.b", false, 0) {
		t.Fatal("unsafe components accepted")
	}
	if !IsSafePathComponent("a.b-c_1", true, 0) || IsSafePathComponent("a.b", true, 2) || !IsSafePathComponent("ab", true, 2) {
		t.Fatal("allowDot/maxLength broken")
	}
	if phpInt("104857600") != 104857600 || phpInt("-1") != -1 || phpInt("12.9") != 12 || phpInt("abc") != 0 || phpInt("05") != 5 {
		t.Fatal("phpInt broken")
	}
	if !phpEmpty("") || !phpEmpty("0") || phpEmpty("00") || phpEmpty("x") {
		t.Fatal("phpEmpty broken")
	}
}

func TestMimeSearch(t *testing.T) {
	if ext, ok := SearchExtensionByMime("image/jpeg", nil); !ok || ext != "jpg" {
		t.Fatalf("image/jpeg -> %q %v", ext, ok)
	}
	if ext, ok := SearchExtensionByMime("image/gif", nil); !ok || ext != "gif" {
		t.Fatalf("image/gif -> %q %v", ext, ok)
	}
	if ext, ok := SearchExtensionByMime("application/octet-stream", nil); !ok || ext != "bin" {
		t.Fatalf("octet-stream -> %q %v", ext, ok)
	}
	if _, ok := SearchExtensionByMime("application/x-nope", nil); ok {
		t.Fatal("unknown mime should not match")
	}
	extra := map[string]string{"zzz": "image/x-custom", "jpg": "image/x-jpg"}
	if ext, ok := SearchExtensionByMime("image/x-custom", extra); !ok || ext != "zzz" {
		t.Fatalf("extra mime -> %q %v", ext, ok)
	}
	if ext, ok := SearchExtensionByMime("image/jpeg", extra); !ok || ext != "jpeg" {
		t.Fatalf("overridden jpg should fall through to jpeg, got %q %v", ext, ok)
	}
	if got := MimeFromExtension("jpg", nil); got != "image/jpeg" {
		t.Fatalf("MimeFromExtension = %q", got)
	}
	if got := MimeFromExtension("unknown", nil); got != "application/octet-stream" {
		t.Fatalf("unknown ext = %q", got)
	}
	if got := MimeFrom("dir/a.svg", nil); got != "image/svg+xml" {
		t.Fatalf("MimeFrom = %q", got)
	}
}

func TestDetectMimeFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pngHeader := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"a.gif", []byte("GIF89a......"), "image/gif"},
		{"a.png", pngHeader, "image/png"},
		{"a.jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0}, "image/jpeg"},
		{"a.pdf", []byte("%PDF-1.7"), "application/pdf"},
		{"a.svg", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`), "image/svg+xml"},
		{"a.html", []byte("<!DOCTYPE html><html></html>"), "text/html"},
		{"a.txt", []byte("hello plain text"), "text/plain"},
		{"empty.bin", []byte{}, "application/x-empty"},
		{"zero.bin", []byte{0, 0, 0, 0}, "application/octet-stream"},
		{"a.wav", []byte("RIFF\x00\x00\x00\x00WAVEfmt "), "audio/x-wav"},
		{"a.webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp"},
		{"a.mp3", []byte("ID3\x03\x00\x00\x00"), "audio/mpeg"},
		{"a.mp4", append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...), "video/mp4"},
		{"a.zip", []byte("PK\x03\x04rest"), "application/zip"},
		{"a.rar", []byte("Rar!\x1a\x07\x00"), "application/x-rar"},
		{"a.7z", []byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C}, "application/x-7z-compressed"},
	}
	for _, c := range cases {
		got, err := detectMimeFile(write(c.name, c.data))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Fatalf("%s: got %q want %q", c.name, got, c.want)
		}
	}

	// OOXML zip is detected as the matching office MIME.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("word/document.xml")
	_, _ = f.Write([]byte("<w:document/>"))
	_ = zw.Close()
	got, err := detectMimeFile(write("a.docx", buf.Bytes()))
	if err != nil || got != "application/vnd.openxmlformats-officedocument.wordprocessingml.document" {
		t.Fatalf("docx mime = %q err=%v", got, err)
	}
}

func TestDefaultConfigMatchesReference(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.InstantCompletion || cfg.ResourceRedisExpire != 604800 || cfg.RootDir != "storage/app/aetherupload" {
		t.Fatalf("defaults: %#v", cfg)
	}
	if cfg.ChunkSize != 1000000 || cfg.ResourceSubdirRule != "month" || cfg.LaxMode || cfg.XAccelRedirect {
		t.Fatalf("defaults: %#v", cfg)
	}
	if cfg.RoutePreprocess != "/aetherupload/preprocess" || cfg.RouteUploading != "/aetherupload/uploading" ||
		cfg.RouteDisplay != "/aetherupload/display" || cfg.RouteDownload != "/aetherupload/download" {
		t.Fatalf("routes: %#v", cfg)
	}
	if len(cfg.ForbiddenExtensions) != 22 || !containsString(cfg.ForbiddenExtensions, "php") {
		t.Fatalf("forbidden: %v", cfg.ForbiddenExtensions)
	}
	g, ok := cfg.Groups["file"]
	if !ok || g.GroupDir != "file" || g.ResourceMaxsize != 104857600 || len(g.ResourceExtensions) != 21 {
		t.Fatalf("groups: %#v", cfg.Groups)
	}
	if cfg.Storage.Driver != "local" || cfg.Storage.S3.Region != "us-east-1" ||
		cfg.Storage.S3.MultipartThreshold != 104857600 || cfg.Storage.S3.PayloadSigning != "hash" {
		t.Fatalf("storage defaults: %#v", cfg.Storage)
	}
}

func TestNewNormalizesCustomConfig(t *testing.T) {
	svc := New(Config{
		BasePath: t.TempDir(),
		Groups: map[string]GroupConfig{
			"video": {ResourceMaxsize: 10, ResourceExtensions: []string{"mp4"}},
		},
		RouteDisplay: "display",
	})
	cfg := svc.Config()
	if cfg.Groups["video"].GroupDir != "video" {
		t.Fatalf("group_dir default = %q", cfg.Groups["video"].GroupDir)
	}
	if cfg.RouteDisplay != "/display" {
		t.Fatalf("route = %q", cfg.RouteDisplay)
	}
	if cfg.ChunkSize != 1000000 || cfg.RootDir != "storage/app/aetherupload" {
		t.Fatalf("missing defaults: %#v", cfg)
	}
	if !strings.HasPrefix(svc.BasePath(), "/") {
		t.Fatalf("basePath = %q", svc.BasePath())
	}
}
