package aetherupload

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	s3PartSize       int64 = 64 * 1024 * 1024
	s3PresignTTL           = 300
	s3MaxAttempts          = 3
	s3RetryBaseSleep       = 200 * time.Millisecond
)

var (
	s3UploadIDRe = regexp.MustCompile(`<UploadId>([^<]+)</UploadId>`)
	s3CodeRe     = regexp.MustCompile(`<Code>([^<]*)</Code>`)
	s3MessageRe  = regexp.MustCompile(`<Message>([^<]*)</Message>`)
	s3AccessRe   = regexp.MustCompile(`<AWSAccessKeyId>[^<]*</AWSAccessKeyId>`)
)

// S3Client is a minimal S3 client: SigV4 signing, PUT / multipart / HEAD /
// DELETE / presigned GET, with retries on transport errors, 5xx and 429.
type S3Client struct {
	cfg       S3Config
	pathStyle bool
	hc        *http.Client
	sleep     func(time.Duration)
	now       func() time.Time
}

type s3Response struct {
	status  int
	headers map[string]string
	body    string
}

// s3SharedHTTPClient reuses one connection pool across storage() calls.
var s3SharedHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ResponseHeaderTimeout: 60 * time.Second,
	},
}

func newS3Client(cfg S3Config, hc *http.Client) (*S3Client, error) {
	for _, req := range []struct{ name, value string }{
		{"region", cfg.Region},
		{"bucket", cfg.Bucket},
		{"access_key", cfg.AccessKey},
		{"secret_key", cfg.SecretKey},
	} {
		if req.value == "" {
			return nil, fmt.Errorf("S3 config missing storage.s3.%s (required for s3 driver)", req.name)
		}
	}
	if cfg.PayloadSigning != "hash" && cfg.PayloadSigning != "unsigned" {
		return nil, errors.New("S3 config storage.s3.payload_signing invalid (expected hash or unsigned)")
	}
	if hc == nil {
		hc = s3SharedHTTPClient
	}
	return &S3Client{
		cfg:       cfg,
		pathStyle: cfg.PathStyle == nil || *cfg.PathStyle,
		hc:        hc,
		sleep:     time.Sleep,
		now:       time.Now,
	}, nil
}

// Key builds the object key: {prefix}{group_dir}/{subdir}/{name}.
func (c *S3Client) Key(groupDir, groupSubDir, name string) string {
	prefix := c.cfg.Prefix
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix + groupDir + "/" + groupSubDir + "/" + name
}

func (c *S3Client) objectURL(key string) (scheme, host, path string) {
	if c.cfg.Endpoint == "" {
		if c.pathStyle {
			return "https", "s3." + c.cfg.Region + ".amazonaws.com", "/" + c.cfg.Bucket + "/" + key
		}
		return "https", c.cfg.Bucket + ".s3." + c.cfg.Region + ".amazonaws.com", "/" + key
	}
	endpoint := c.cfg.Endpoint
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "https", "", "/" + key
	}
	scheme = u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	base := strings.TrimRight(u.Path, "/")
	port := ""
	if u.Port() != "" {
		port = ":" + u.Port()
	}
	if c.pathStyle {
		return scheme, u.Host, base + "/" + c.cfg.Bucket + "/" + key
	}
	return scheme, c.cfg.Bucket + "." + u.Hostname() + port, base + "/" + key
}

// Put uploads a local file with a single PUT.
func (c *S3Client) Put(key, localPath, contentType string) error {
	size, err := fileSize(localPath)
	if err != nil {
		return err
	}
	resp, err := c.call("PUT", key, "", map[string]string{"Content-Type": contentType}, nil, localPath, 0, size)
	if err != nil {
		return err
	}
	if resp.status != 200 {
		return c.fail("PUT", key, resp)
	}
	return nil
}

// Head returns true for 200 and false for 404; other statuses are errors.
func (c *S3Client) Head(key string) (bool, error) {
	resp, err := c.call("HEAD", key, "", nil, nil, "", 0, 0)
	if err != nil {
		return false, err
	}
	switch resp.status {
	case 200:
		return true, nil
	case 404:
		return false, nil
	default:
		return false, c.fail("HEAD", key, resp)
	}
}

// Delete removes an object (missing is treated as success).
func (c *S3Client) Delete(key string) error {
	resp, err := c.call("DELETE", key, "", nil, nil, "", 0, 0)
	if err != nil {
		return err
	}
	switch resp.status {
	case 200, 204, 404:
		return nil
	default:
		return c.fail("DELETE", key, resp)
	}
}

// Presign returns a presigned GET URL valid for s3PresignTTL seconds.
func (c *S3Client) Presign(key string, responseParams map[string]string) string {
	scheme, host, path := c.objectURL(key)
	names := make([]string, 0, len(responseParams))
	for name := range responseParams {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, awsEncode(name, true)+"="+awsEncode(responseParams[name], true))
	}
	signed := presignQuery(
		"GET", path, strings.Join(parts, "&"),
		map[string]string{"host": host},
		c.cfg.AccessKey, c.cfg.SecretKey, c.cfg.Region, "s3",
		c.now().UTC().Format("20060102T150405Z"), s3PresignTTL,
	)
	return scheme + "://" + host + path + "?" + signed
}

// UploadMultipartOrPut picks multipart when the file exceeds the threshold.
func (c *S3Client) UploadMultipartOrPut(key, localPath, contentType string) error {
	size, err := fileSize(localPath)
	if err != nil {
		return err
	}
	if size > c.cfg.MultipartThreshold {
		return c.Multipart(key, localPath, contentType)
	}
	return c.Put(key, localPath, contentType)
}

// Multipart uploads a file in 64MB parts.
func (c *S3Client) Multipart(key, localPath, contentType string) error {
	initResp, err := c.call("POST", key, "uploads=", map[string]string{"Content-Type": contentType}, nil, "", 0, 0)
	if err != nil {
		return err
	}
	m := s3UploadIDRe.FindStringSubmatch(initResp.body)
	if initResp.status != 200 || m == nil {
		return c.fail("CreateMultipartUpload", key, initResp)
	}
	uploadID := html.UnescapeString(m[1])
	fileSize, err := fileSize(localPath)
	if err != nil {
		return err
	}
	partCount := int((fileSize + s3PartSize - 1) / s3PartSize)
	type part struct {
		number int
		etag   string
	}
	parts := make([]part, 0, partCount)
	for i := 1; i <= partCount; i++ {
		offset := int64(i-1) * s3PartSize
		size := s3PartSize
		if fileSize-offset < size {
			size = fileSize - offset
		}
		query := "partNumber=" + strconv.Itoa(i) + "&uploadId=" + awsEncode(uploadID, true)
		resp, err := c.call("PUT", key, query, map[string]string{"Content-Type": contentType}, nil, localPath, offset, size)
		if err != nil {
			c.abort(key, uploadID)
			return err
		}
		etag, ok := resp.headers["etag"]
		if resp.status != 200 || !ok {
			c.abort(key, uploadID)
			return c.fail("UploadPart#"+strconv.Itoa(i), key, resp)
		}
		parts = append(parts, part{i, etag})
	}

	var xml strings.Builder
	xml.WriteString("<CompleteMultipartUpload>")
	for _, p := range parts {
		xml.WriteString("<Part><PartNumber>")
		xml.WriteString(strconv.Itoa(p.number))
		xml.WriteString("</PartNumber><ETag>")
		xml.WriteString(xmlEscapeText(p.etag))
		xml.WriteString("</ETag></Part>")
	}
	xml.WriteString("</CompleteMultipartUpload>")

	complete, completeErr := c.call("POST", key, "uploadId="+awsEncode(uploadID, true), map[string]string{"Content-Type": "application/xml"}, []byte(xml.String()), "", 0, 0)
	if completeErr != nil {
		if ok, _ := c.Head(key); ok {
			return nil
		}
		c.abort(key, uploadID)
		return completeErr
	}
	if complete.status == 200 && !strings.Contains(strings.ToLower(complete.body), "<error") {
		return nil
	}
	if ok, _ := c.Head(key); ok {
		return nil
	}
	c.abort(key, uploadID)
	return c.fail("CompleteMultipartUpload", key, complete)
}

func (c *S3Client) abort(key, uploadID string) {
	_, _ = c.call("DELETE", key, "uploadId="+awsEncode(uploadID, true), nil, nil, "", 0, 0)
}

func (c *S3Client) call(method, key, query string, headers map[string]string, body []byte, bodyFile string, bodyOffset, bodySize int64) (s3Response, error) {
	scheme, host, path := c.objectURL(key)

	payloadHash, err := c.payloadHash(body, bodyFile, bodyOffset, bodySize)
	if err != nil {
		return s3Response{}, err
	}
	amzDate := c.now().UTC().Format("20060102T150405Z")
	signedHeaders := map[string]string{
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	auth := authorizationHeader(method, path, query, signedHeaders, payloadHash,
		c.cfg.AccessKey, c.cfg.SecretKey, c.cfg.Region, "s3", amzDate)

	rawURL := scheme + "://" + host + path
	if query != "" {
		rawURL += "?" + query
	}

	attempt := 0
	for {
		attempt++
		var reader io.Reader
		var file *os.File
		var contentLength int64
		switch {
		case bodyFile != "":
			file, err = os.Open(bodyFile)
			if err != nil {
				return s3Response{}, fmt.Errorf("S3 %s failed: cannot open local file: %v (key=%s)", method, err, key)
			}
			reader = io.NewSectionReader(file, bodyOffset, bodySize)
			contentLength = bodySize
		case body != nil:
			reader = bytes.NewReader(body)
			contentLength = int64(len(body))
		}

		req, reqErr := http.NewRequest(method, rawURL, reader)
		if reqErr != nil {
			if file != nil {
				file.Close()
			}
			return s3Response{}, reqErr
		}
		if contentLength > 0 || body != nil || bodyFile != "" {
			req.ContentLength = contentLength
		}
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		req.Host = host
		req.Header.Set("x-amz-content-sha256", payloadHash)
		req.Header.Set("x-amz-date", amzDate)
		req.Header.Set("Authorization", auth)

		httpResp, doErr := c.hc.Do(req)
		var respBody []byte
		var readErr error
		if doErr == nil {
			respBody, readErr = io.ReadAll(httpResp.Body)
			httpResp.Body.Close()
		}
		if file != nil {
			file.Close()
		}
		if doErr == nil && readErr != nil {
			doErr = readErr
		}
		if doErr != nil {
			if attempt >= s3MaxAttempts {
				return s3Response{}, fmt.Errorf("S3 %s failed: transport error: %v (key=%s)", method, doErr, key)
			}
			c.sleep(s3RetryBaseSleep * time.Duration(attempt))
			continue
		}

		respHeaders := make(map[string]string, len(httpResp.Header))
		for name, values := range httpResp.Header {
			if len(values) > 0 {
				respHeaders[strings.ToLower(name)] = values[0]
			}
		}
		resp := s3Response{status: httpResp.StatusCode, headers: respHeaders, body: string(respBody)}
		if (resp.status >= 500 || resp.status == 429) && attempt < s3MaxAttempts {
			c.sleep(s3RetryBaseSleep * time.Duration(attempt))
			continue
		}
		return resp, nil
	}
}

func (c *S3Client) payloadHash(body []byte, bodyFile string, bodyOffset, bodySize int64) (string, error) {
	if c.cfg.PayloadSigning == "unsigned" {
		return "UNSIGNED-PAYLOAD", nil
	}
	if bodyFile == "" {
		return sha256Hex(body), nil
	}
	fileSize, err := fileSize(bodyFile)
	if err != nil {
		return "", err
	}
	f, err := os.Open(bodyFile)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if bodyOffset == 0 && bodySize == fileSize {
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	} else {
		if _, err := io.Copy(h, io.NewSectionReader(f, bodyOffset, bodySize)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (c *S3Client) fail(op, key string, resp s3Response) error {
	body := resp.body
	if len(c.cfg.AccessKey) >= 8 {
		body = strings.ReplaceAll(body, c.cfg.AccessKey, "***")
	}
	body = s3AccessRe.ReplaceAllString(body, "<AWSAccessKeyId>***</AWSAccessKeyId>")
	code := ""
	if m := s3CodeRe.FindStringSubmatch(body); m != nil {
		code = m[1]
	}
	message := ""
	if m := s3MessageRe.FindStringSubmatch(body); m != nil {
		message = m[1]
	} else if len(body) > 200 {
		message = body[:200]
	} else {
		message = body
	}
	return fmt.Errorf("S3 %s failed: HTTP %d %s %s (key=%s)", op, resp.status, code, message, key)
}

func xmlEscapeText(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func fileSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// S3Storage adapts S3Client to the Storage interface.
type S3Storage struct {
	client *S3Client
}

func newS3Storage(cfg S3Config) (*S3Storage, error) {
	c, err := newS3Client(cfg, nil)
	if err != nil {
		return nil, err
	}
	return &S3Storage{client: c}, nil
}

func (s *S3Storage) Publish(localPath, groupDir, groupSubDir, name string) error {
	key := s.client.Key(groupDir, groupSubDir, name)
	exists, err := s.client.Head(key)
	if err != nil {
		return fmt.Errorf("%w: %v", errRenameResourceFail, err)
	}
	if !exists {
		contentType, _ := detectMimeFile(localPath)
		if contentType == "" || contentType == "application/x-empty" {
			contentType = "application/octet-stream"
		}
		if err := s.client.UploadMultipartOrPut(key, localPath, contentType); err != nil {
			return fmt.Errorf("%w: %v", errRenameResourceFail, err)
		}
	}
	if err := os.Remove(localPath); err != nil {
		return errDeleteResourceFail
	}
	return nil
}

func (s *S3Storage) Exists(groupDir, groupSubDir, name string) (bool, error) {
	return s.client.Head(s.client.Key(groupDir, groupSubDir, name))
}

func (s *S3Storage) Delete(groupDir, groupSubDir, name string) error {
	return s.client.Delete(s.client.Key(groupDir, groupSubDir, name))
}

func (s *S3Storage) URL(groupDir, groupSubDir, name string, responseParams map[string]string) (string, bool) {
	return s.client.Presign(s.client.Key(groupDir, groupSubDir, name), responseParams), true
}
