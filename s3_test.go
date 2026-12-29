package aetherupload

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	sigTestAccess = "AKIDEXAMPLE"
	sigTestSecret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
	sigTestDate   = "20150830T123600Z"
	sigEmptyHash  = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

func TestSigV4GetVanillaVector(t *testing.T) {
	headers := map[string]string{"Host": "example.amazonaws.com", "X-Amz-Date": sigTestDate}
	creq := canonicalRequest("GET", "/", "", headers, sigEmptyHash)
	wantCreq := "GET\n/\n\nhost:example.amazonaws.com\nx-amz-date:" + sigTestDate + "\n\nhost;x-amz-date\n" + sigEmptyHash
	if creq != wantCreq {
		t.Fatalf("canonicalRequest mismatch:\n%q\nwant:\n%q", creq, wantCreq)
	}
	sts := stringToSign(sigTestDate, "20150830", "us-east-1", "service", creq)
	wantSts := "AWS4-HMAC-SHA256\n" + sigTestDate + "\n20150830/us-east-1/service/aws4_request\n" +
		"bb579772317eb040ac9ed261061d46c1f17a8133879d6129b6e1c25292927e63"
	if sts != wantSts {
		t.Fatalf("stringToSign mismatch:\n%q\nwant:\n%q", sts, wantSts)
	}
	auth := authorizationHeader("GET", "/", "", headers, sigEmptyHash, sigTestAccess, sigTestSecret, "us-east-1", "service", sigTestDate)
	wantAuth := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, " +
		"SignedHeaders=host;x-amz-date, " +
		"Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
	if auth != wantAuth {
		t.Fatalf("authorization mismatch:\n%q\nwant:\n%q", auth, wantAuth)
	}
}

func TestSigV4HeaderTrimVector(t *testing.T) {
	headers := map[string]string{
		"Host":       "example.amazonaws.com",
		"My-Header1": "value1",
		"My-Header2": `"a   b   c"`,
		"X-Amz-Date": sigTestDate,
	}
	creq := canonicalRequest("GET", "/", "", headers, sigEmptyHash)
	want := "GET\n/\n\nhost:example.amazonaws.com\nmy-header1:value1\nmy-header2:\"a b c\"\nx-amz-date:" +
		sigTestDate + "\n\nhost;my-header1;my-header2;x-amz-date\n" + sigEmptyHash
	if creq != want {
		t.Fatalf("canonicalRequest mismatch:\n%q\nwant:\n%q", creq, want)
	}
	auth := authorizationHeader("GET", "/", "", headers, sigEmptyHash, sigTestAccess, sigTestSecret, "us-east-1", "service", sigTestDate)
	if !strings.Contains(auth, "Signature=acc3ed3afb60bb290fc8d2dd0098b9911fcaa05412b367055dee359757a9c736") {
		t.Fatalf("auth = %q", auth)
	}
}

func TestSigV4PostFormVector(t *testing.T) {
	body := []byte("Param1=value1")
	hash := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(hash[:])
	if payloadHash != "9095672bbd1f56dfc5b65f3e153adc8731a4a654192329106275f4c7b24d0b6e" {
		t.Fatalf("payload hash = %q", payloadHash)
	}
	headers := map[string]string{
		"Content-Type":   "application/x-www-form-urlencoded",
		"Host":           "example.amazonaws.com",
		"X-Amz-Date":     sigTestDate,
		"Content-Length": "13",
	}
	auth := authorizationHeader("POST", "/", "", headers, payloadHash, sigTestAccess, sigTestSecret, "us-east-1", "service", sigTestDate)
	if !strings.Contains(auth, "Signature=fec50118d90ecf934441dd37fb9a49bd7f5adb6450802ca3a0977623bbb7c27f") {
		t.Fatalf("auth = %q", auth)
	}
}

func TestSigV4PresignQuery(t *testing.T) {
	query := presignQuery("GET", "/bucket/a.gif", "", map[string]string{"host": "s3.example.com"},
		sigTestAccess, sigTestSecret, "us-east-1", "s3", sigTestDate, 300)
	for _, want := range []string{
		"X-Amz-Algorithm=AWS4-HMAC-SHA256",
		"X-Amz-Credential=AKIDEXAMPLE%2F20150830%2Fus-east-1%2Fs3%2Faws4_request",
		"X-Amz-Date=" + sigTestDate,
		"X-Amz-Expires=300",
		"X-Amz-SignedHeaders=host",
	} {
		if !strings.Contains(query, want) {
			t.Fatalf("query missing %q: %s", want, query)
		}
	}
	if !strings.HasSuffix(query, "&X-Amz-Signature=") && strings.Contains(query, "&X-Amz-Signature=") {
		parts := strings.Split(query, "X-Amz-Signature=")
		if len(parts) != 2 || len(parts[1]) != 64 {
			t.Fatalf("bad signature part: %s", query)
		}
	} else {
		t.Fatalf("missing signature: %s", query)
	}
}

func testS3Config() S3Config {
	return S3Config{
		Endpoint:           "http://127.0.0.1:9900",
		Region:             "us-east-1",
		Bucket:             "b",
		AccessKey:          sigTestAccess,
		SecretKey:          sigTestSecret,
		PathStyle:          BoolPtr(true),
		Prefix:             "",
		MultipartThreshold: 104857600,
		PayloadSigning:     "hash",
	}
}

func mustS3Client(t *testing.T, cfg S3Config, hc *http.Client) *s3Client {
	t.Helper()
	c, err := newS3Client(cfg, hc)
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(time.Duration) {}
	return c
}

func TestS3PutSendsExactSignedRequest(t *testing.T) {
	type captured struct {
		method, path string
		headers      http.Header
		body         []byte
	}
	var got captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = captured{r.Method, r.URL.Path, r.Header.Clone(), body}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "a.gif")
	content := []byte("GIF89a")
	if err := os.WriteFile(file, content, 0644); err != nil {
		t.Fatal(err)
	}
	cfg := testS3Config()
	cfg.Endpoint = srv.URL
	cfg.Prefix = "up/"
	client := mustS3Client(t, cfg, nil)
	key := client.Key("gd", "sub", "a.gif")
	if key != "up/gd/sub/a.gif" {
		t.Fatalf("key = %q", key)
	}
	if err := client.Put(key, file, "image/gif"); err != nil {
		t.Fatal(err)
	}
	if got.method != "PUT" || got.path != "/b/up/gd/sub/a.gif" {
		t.Fatalf("request = %s %s", got.method, got.path)
	}
	sum := sha256.Sum256(content)
	if got.headers.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) {
		t.Fatalf("payload hash = %q", got.headers.Get("X-Amz-Content-Sha256"))
	}
	if got.headers.Get("Content-Type") != "image/gif" {
		t.Fatalf("content-type = %q", got.headers.Get("Content-Type"))
	}
	if string(got.body) != string(content) {
		t.Fatalf("body = %q", got.body)
	}
	auth := got.headers.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") {
		t.Fatalf("auth = %q", auth)
	}
	if !strings.Contains(auth, "SignedHeaders=host;x-amz-content-sha256;x-amz-date") {
		t.Fatalf("auth signed headers = %q", auth)
	}
	if strings.Contains(auth, sigTestSecret) {
		t.Fatal("secret leaked in Authorization")
	}
}

func TestS3ObjectURLMatrix(t *testing.T) {
	cases := []struct {
		name      string
		overrides func(*S3Config)
		want      string
	}{
		{"aws path style", func(c *S3Config) { c.Endpoint = ""; c.Region = "eu-west-1" }, "https://s3.eu-west-1.amazonaws.com/b/gd/sub/a.gif"},
		{"aws virtual host", func(c *S3Config) { c.Endpoint = ""; c.Region = "eu-west-1"; c.PathStyle = BoolPtr(false) }, "https://b.s3.eu-west-1.amazonaws.com/gd/sub/a.gif"},
		{"endpoint base path", func(c *S3Config) { c.Endpoint = "http://h:9900/base" }, "http://h:9900/base/b/gd/sub/a.gif"},
		{"endpoint virtual host", func(c *S3Config) { c.Endpoint = "http://h:9900/base"; c.PathStyle = BoolPtr(false) }, "http://b.h:9900/base/gd/sub/a.gif"},
		{"endpoint without scheme", func(c *S3Config) { c.Endpoint = "minio.local:9000" }, "https://minio.local:9000/b/gd/sub/a.gif"},
	}
	for _, tc := range cases {
		cfg := testS3Config()
		tc.overrides(&cfg)
		client := mustS3Client(t, cfg, nil)
		scheme, host, path := client.objectURL("gd/sub/a.gif")
		if got := scheme + "://" + host + path; got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestS3KeyJoinsPrefix(t *testing.T) {
	cfg := testS3Config()
	cfg.Prefix = "up"
	c := mustS3Client(t, cfg, nil)
	if got := c.Key("gd", "sub", "name.gif"); got != "up/gd/sub/name.gif" {
		t.Fatalf("key = %q", got)
	}
	cfg.Prefix = "up/"
	c = mustS3Client(t, cfg, nil)
	if got := c.Key("gd", "sub", "name.gif"); got != "up/gd/sub/name.gif" {
		t.Fatalf("key = %q", got)
	}
	cfg.Prefix = ""
	c = mustS3Client(t, cfg, nil)
	if got := c.Key("gd", "sub", "name.gif"); got != "gd/sub/name.gif" {
		t.Fatalf("key = %q", got)
	}
}

func TestS3ConfigValidation(t *testing.T) {
	cfg := testS3Config()
	cfg.Bucket = ""
	if _, err := newS3Client(cfg, nil); err == nil || !strings.Contains(err.Error(), "storage.s3.bucket") {
		t.Fatalf("err = %v", err)
	}
	cfg = testS3Config()
	cfg.PayloadSigning = "weird"
	if _, err := newS3Client(cfg, nil); err == nil {
		t.Fatal("invalid payload_signing must fail")
	}
}

func TestS3HeadStatuses(t *testing.T) {
	status := 200
	hits := 0
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(status)
		if body != "" && r.Method != "HEAD" {
			_, _ = io.WriteString(w, body)
		}
	}))
	defer srv.Close()
	cfg := testS3Config()
	cfg.Endpoint = srv.URL
	client := mustS3Client(t, cfg, nil)

	if ok, err := client.Head("gd/sub/a.gif"); err != nil || !ok {
		t.Fatalf("200 -> %v %v", ok, err)
	}
	status = 404
	if ok, err := client.Head("gd/sub/a.gif"); err != nil || ok {
		t.Fatalf("404 -> %v %v", ok, err)
	}
	status = 403
	hits = 0
	_, err := client.Head("gd/sub/a.gif")
	if err == nil {
		t.Fatal("403 must be an error")
	}
	msg := err.Error()
	for _, want := range []string{"HTTP 403", "gd/sub/a.gif"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q missing %q", msg, want)
		}
	}
	if hits != 1 {
		t.Fatalf("403 retried %d times", hits)
	}
}

func TestS3DeleteIdempotentAndRetries(t *testing.T) {
	var statuses []int
	hits := 0
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		s := statuses[0]
		if len(statuses) > 1 {
			statuses = statuses[1:]
		}
		w.WriteHeader(s)
		if body != "" && r.Method != "HEAD" {
			_, _ = io.WriteString(w, body)
		}
	}))
	defer srv.Close()
	cfg := testS3Config()
	cfg.Endpoint = srv.URL
	client := mustS3Client(t, cfg, nil)

	statuses = []int{204}
	if err := client.Delete("gd/sub/a.gif"); err != nil {
		t.Fatal(err)
	}
	statuses = []int{404}
	if err := client.Delete("gd/sub/a.gif"); err != nil {
		t.Fatalf("404 must be idempotent success: %v", err)
	}
	statuses = []int{500, 500, 500}
	body = "<Error><Code>InternalError</Code><Message>boom</Message></Error>"
	hits = 0
	if err := client.Delete("gd/sub/a.gif"); err == nil {
		t.Fatal("500 must fail after retries")
	}
	if hits != 3 {
		t.Fatalf("500 retried %d times, want 3", hits)
	}
}

func TestS3MultipartSuccessAndAbort(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	var completeBody string
	var abortSeen bool
	mode := "success"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Query().Has("uploads"):
			seen = append(seen, "init")
			_, _ = io.WriteString(w, `<InitiateMultipartUploadResult><UploadId>up1</UploadId></InitiateMultipartUploadResult>`)
		case r.Method == "PUT":
			seen = append(seen, "part:"+r.URL.Query().Get("partNumber")+":"+r.URL.Query().Get("uploadId"))
			if mode == "part-fail" {
				w.WriteHeader(403)
				_, _ = io.WriteString(w, `<Error><Code>AccessDenied</Code><Message>no</Message></Error>`)
				return
			}
			w.Header().Set("ETag", `"etag1"`)
			w.WriteHeader(200)
		case r.Method == "POST" && r.URL.Query().Get("uploadId") != "":
			b, _ := io.ReadAll(r.Body)
			completeBody = string(b)
			seen = append(seen, "complete")
			if mode == "complete-error-body" {
				_, _ = io.WriteString(w, `<Error><Code>InternalError</Code><Message>boom</Message></Error>`)
				return
			}
			_, _ = io.WriteString(w, `<CompleteMultipartUploadResult/>`)
		case r.Method == "DELETE" && r.URL.Query().Get("uploadId") != "":
			seen = append(seen, "abort")
			abortSeen = true
			w.WriteHeader(204)
		case r.Method == "HEAD":
			w.WriteHeader(404)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "a.gif")
	if err := os.WriteFile(file, []byte("GIF89a-small"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := testS3Config()
	cfg.Endpoint = srv.URL
	cfg.MultipartThreshold = 1
	client := mustS3Client(t, cfg, nil)

	if err := client.UploadMultipartOrPut("gd/sub/a.gif", file, "image/gif"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || seen[0] != "init" || seen[1] != "part:1:up1" || seen[2] != "complete" {
		t.Fatalf("seen = %v", seen)
	}
	if !strings.Contains(completeBody, `<PartNumber>1</PartNumber><ETag>"etag1"</ETag>`) {
		t.Fatalf("complete body = %q", completeBody)
	}

	// part failure triggers abort
	mode = "part-fail"
	seen = nil
	abortSeen = false
	if err := client.Multipart("gd/sub/a.gif", file, "image/gif"); err == nil || !strings.Contains(err.Error(), "UploadPart#1") {
		t.Fatalf("part-fail err = %v", err)
	}
	if !abortSeen {
		t.Fatalf("abort not called: %v", seen)
	}

	// complete 200 with embedded <Error> still fails, confirms with HEAD then aborts
	mode = "complete-error-body"
	seen = nil
	abortSeen = false
	if err := client.Multipart("gd/sub/a.gif", file, "image/gif"); err == nil || !strings.Contains(err.Error(), "CompleteMultipartUpload") {
		t.Fatalf("complete-error err = %v", err)
	}
	if !abortSeen {
		t.Fatalf("abort not called: %v", seen)
	}
}
