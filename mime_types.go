package aetherupload

import (
	"path"
	"sort"
)

type mimeEntry struct {
	ext  string
	mime string
}

var builtinMimes = append(append([]mimeEntry{}, mimeEntriesA...), mimeEntriesB...)

var builtinMimeByExt = func() map[string]string {
	m := make(map[string]string, len(builtinMimes))
	for _, e := range builtinMimes {
		m[e.ext] = e.mime
	}
	return m
}()

// MimeFromExtension returns the MIME type for an extension, with extra map
// entries overriding builtin ones. Unknown extensions return application/octet-stream.
func MimeFromExtension(ext string, extra map[string]string) string {
	if v, ok := extra[ext]; ok {
		return v
	}
	if v, ok := builtinMimeByExt[ext]; ok {
		return v
	}
	return "application/octet-stream"
}

// SearchExtensionByMime returns the first extension mapping to mimeType,
// preserving the reference map order (extra entries override in place and
// extra-only extensions are appended in sorted order).
func SearchExtensionByMime(mimeType string, extra map[string]string) (string, bool) {
	for _, e := range builtinMimes {
		v := e.mime
		if ov, ok := extra[e.ext]; ok {
			v = ov
		}
		if v == mimeType {
			return e.ext, true
		}
	}
	var extraOnly []string
	for ext := range extra {
		if _, ok := builtinMimeByExt[ext]; !ok {
			extraOnly = append(extraOnly, ext)
		}
	}
	sort.Strings(extraOnly)
	for _, ext := range extraOnly {
		if extra[ext] == mimeType {
			return ext, true
		}
	}
	return "", false
}

// MimeFrom returns the MIME type based on a filename's extension.
func MimeFrom(filename string, extra map[string]string) string {
	return MimeFromExtension(ExtensionOf(path.Base(filename)), extra)
}
