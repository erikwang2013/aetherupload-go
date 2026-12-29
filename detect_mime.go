package aetherupload

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
)

// detectMimeFile returns the MIME type of a file using the same handful of
// signatures PHP's fileinfo reports for the common upload types, falling back
// to net/http's detector.
func detectMimeFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if fi.Size() == 0 {
		return "application/x-empty", nil
	}

	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]

	switch {
	case len(head) >= 6 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a"):
		return "image/gif", nil
	case bytes.HasPrefix(head, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return "image/png", nil
	case len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF:
		return "image/jpeg", nil
	case len(head) >= 12 && string(head[:4]) == "RIFF":
		switch string(head[8:12]) {
		case "WEBP":
			return "image/webp", nil
		case "WAVE":
			return "audio/x-wav", nil
		case "AVI ":
			return "video/x-msvideo", nil
		}
	case len(head) >= 2 && head[0] == 'B' && head[1] == 'M':
		return "image/bmp", nil
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return "application/pdf", nil
	case bytes.HasPrefix(head, []byte("PK\x03\x04")) || bytes.HasPrefix(head, []byte("PK\x05\x06")):
		return detectZipMime(path), nil
	case bytes.HasPrefix(head, []byte("Rar!\x1a\x07")):
		return "application/x-rar", nil
	case bytes.HasPrefix(head, []byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C}):
		return "application/x-7z-compressed", nil
	case bytes.HasPrefix(head, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}):
		return detectOleMime(path), nil
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		brand := string(head[8:12])
		switch {
		case strings.HasPrefix(brand, "qt"):
			return "video/quicktime", nil
		case strings.HasPrefix(brand, "3gp"):
			return "video/3gpp", nil
		case strings.HasPrefix(brand, "M4A"):
			return "audio/mp4", nil
		default:
			return "video/mp4", nil
		}
	case bytes.HasPrefix(head, []byte("ID3")):
		return "audio/mpeg", nil
	case len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0 && head[1]&0x06 != 0:
		return "audio/mpeg", nil
	case bytes.HasPrefix(head, []byte("OggS")):
		if bytes.Contains(head, []byte("theora")) {
			return "video/ogg", nil
		}
		return "audio/ogg", nil
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		if bytes.Contains(head, []byte("webm")) {
			return "video/webm", nil
		}
		return "video/x-matroska", nil
	case bytes.HasPrefix(head, []byte("FLV")):
		return "video/x-flv", nil
	}

	trimmed := bytes.TrimLeft(bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF}), " \t\r\n")
	lower := bytes.ToLower(trimmed)
	if bytes.Contains(lower, []byte("<svg")) &&
		(bytes.HasPrefix(lower, []byte("<?xml")) || bytes.HasPrefix(lower, []byte("<svg")) || bytes.HasPrefix(lower, []byte("<!doctype svg"))) {
		return "image/svg+xml", nil
	}
	if bytes.HasPrefix(lower, []byte("<!doctype html")) || bytes.HasPrefix(lower, []byte("<html")) {
		return "text/html", nil
	}

	ct := http.DetectContentType(head)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	switch ct {
	case "audio/wave", "audio/wav":
		ct = "audio/x-wav"
	case "application/octet-stream":
		if looksLikeText(head) {
			ct = "text/plain"
		}
	}
	return ct, nil
}

func detectZipMime(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "application/zip"
	}
	defer zr.Close()
	for _, f := range zr.File {
		switch {
		case strings.HasPrefix(f.Name, "word/"):
			return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		case strings.HasPrefix(f.Name, "xl/"):
			return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		case strings.HasPrefix(f.Name, "ppt/"):
			return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		}
	}
	return "application/zip"
}

func detectOleMime(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "application/x-ole-storage"
	}
	defer f.Close()
	buf := make([]byte, 1<<20)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	hasUTF16 := func(s string) bool {
		enc := make([]byte, 0, len(s)*2)
		for i := 0; i < len(s); i++ {
			enc = append(enc, s[i], 0)
		}
		return bytes.Contains(buf, enc)
	}
	switch {
	case hasUTF16("WordDocument"):
		return "application/msword"
	case hasUTF16("PowerPoint Document"):
		return "application/vnd.ms-powerpoint"
	case hasUTF16("Workbook"), hasUTF16("Book"):
		return "application/vnd.ms-excel"
	}
	return "application/x-ole-storage"
}

func looksLikeText(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	for _, b := range head {
		if b == 0 {
			return false
		}
	}
	return true
}
