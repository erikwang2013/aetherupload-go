package aetherupload

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestS3MultipartCompleteErrorButHeadConfirmsSuccess(t *testing.T) {
	abortCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Query().Has("uploads"):
			_, _ = fmt.Fprint(w, `<InitiateMultipartUploadResult><UploadId>up1</UploadId></InitiateMultipartUploadResult>`)
		case r.Method == "PUT":
			w.Header().Set("ETag", `"e1"`)
			w.WriteHeader(200)
		case r.Method == "POST" && r.URL.Query().Get("uploadId") == "up1":
			w.WriteHeader(200)
			_, _ = fmt.Fprint(w, `<Error><Code>InternalError</Code><Message>boom</Message></Error>`)
		case r.Method == "DELETE":
			abortCalled = true
			w.WriteHeader(204)
		case r.Method == "HEAD":
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "a.gif")
	if err := os.WriteFile(file, []byte("GIF89a"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := testS3Config()
	cfg.Endpoint = srv.URL
	client := mustS3Client(t, cfg, nil)
	if err := client.Multipart("gd/sub/a.gif", file, "image/gif"); err != nil {
		t.Fatalf("HEAD confirmation should turn complete error into success: %v", err)
	}
	if abortCalled {
		t.Fatal("abort must not be called when HEAD confirms the object exists")
	}
}

func TestS3BodyReadTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "a.gif")
	if err := os.WriteFile(file, []byte("GIF89a"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := testS3Config()
	cfg.Endpoint = srv.URL
	client := mustS3Client(t, cfg, nil)
	client.bodyReadTimeout = 30 * time.Millisecond
	start := time.Now()
	err := client.Put("gd/sub/a.gif", file, "image/gif")
	if err == nil || !strings.Contains(err.Error(), "transport error") {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("body read timeout took too long: %v", elapsed)
	}
}

func TestS3ControlTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	cfg := testS3Config()
	cfg.Endpoint = srv.URL
	client := mustS3Client(t, cfg, nil)
	client.controlTimeout = 30 * time.Millisecond
	start := time.Now()
	_, err := client.Head("gd/sub/a.gif")
	if err == nil || !strings.Contains(err.Error(), "transport error") {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("control timeout took too long: %v", elapsed)
	}
}
