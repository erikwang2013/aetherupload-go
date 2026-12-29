package aetherupload

import (
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
)

const accelPrefix = "/internal-aetherupload/"

var inlineBlockedExtensions = map[string]bool{
	"svg": true, "svgz": true, "html": true, "htm": true, "xml": true,
	"xhtml": true, "xht": true, "xsl": true, "js": true, "mjs": true,
}

var downloadNameSanitizer = regexp.MustCompile(`[\x00-\x1f\x7f"\\/]`)

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func attachmentDisposition(name string) string {
	escaped := strings.ReplaceAll(name, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `attachment; filename="` + escaped + `"; filename*=UTF-8''` + awsEncode(name, true)
}

func (s *Service) resolveResource(uri string) (*Resource, *groupSettings, bool) {
	params, err := DecodeSavedPath(uri)
	if err != nil {
		return nil, nil, false
	}
	g, err := s.resolveGroup(params.Group)
	if err != nil {
		return nil, nil, false
	}
	res := newResource(g, params.GroupSubDir, params.ResourceName)
	exists, err := res.Exists()
	if err != nil || !exists {
		return nil, nil, false
	}
	return res, g, true
}

// Display serves a resource inline (or forces attachment for inline-executable
// extensions, redirects to a presigned S3 URL, or delegates to nginx via
// X-Accel-Redirect).
func (s *Service) Display(w http.ResponseWriter, r *http.Request, uri string) {
	res, g, ok := s.resolveResource(uri)
	if !ok {
		writeText(w, http.StatusNotFound, "display fail")
		return
	}
	inlineBlocked := inlineBlockedExtensions[strings.ToLower(ExtensionOf(res.Name))]
	responseParams := map[string]string{}
	if inlineBlocked {
		responseParams["response-content-disposition"] = attachmentDisposition(res.Name)
	}

	st, err := s.storage()
	if err != nil {
		writeText(w, http.StatusNotFound, "display fail")
		return
	}
	if url, ok := st.URL(res.GroupDir, res.GroupSubDir, res.Name, responseParams); ok && url != "" {
		w.Header().Set("Location", url)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusFound)
		return
	}

	if g.xAccelRedirect {
		w.Header().Set("X-Accel-Redirect", accelPrefix+res.GroupDir+"/"+res.GroupSubDir+"/"+res.Name)
		if inlineBlocked {
			w.Header().Set("Content-Disposition", `attachment; filename="`+res.Name+`"`)
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		return
	}

	downloadName := ""
	if inlineBlocked {
		downloadName = res.Name
	}
	s.serveFile(w, r, res, g, downloadName, "display fail")
}

// Download serves a resource as an attachment with an optional client-chosen
// file name (sanitized before it reaches any header).
func (s *Service) Download(w http.ResponseWriter, r *http.Request, uri, newName string) {
	res, g, ok := s.resolveResource(uri)
	if !ok {
		writeText(w, http.StatusNotFound, "download fail")
		return
	}
	sanitized := downloadNameSanitizer.ReplaceAllString(newName, "_")
	newResource := GetFileName(sanitized, ExtensionOf(res.Name))

	st, err := s.storage()
	if err != nil {
		writeText(w, http.StatusNotFound, "download fail")
		return
	}
	if url, ok := st.URL(res.GroupDir, res.GroupSubDir, res.Name, map[string]string{
		"response-content-disposition": attachmentDisposition(newResource),
	}); ok && url != "" {
		w.Header().Set("Location", url)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusFound)
		return
	}

	if g.xAccelRedirect {
		w.Header().Set("X-Accel-Redirect", accelPrefix+res.GroupDir+"/"+res.GroupSubDir+"/"+res.Name)
		w.Header().Set("Content-Disposition", `attachment; filename="`+newResource+`"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		return
	}

	s.serveFile(w, r, res, g, newResource, "download fail")
}

func (s *Service) serveFile(w http.ResponseWriter, r *http.Request, res *Resource, g *groupSettings, downloadName, failBody string) {
	f, err := os.Open(res.RealPath)
	if err != nil {
		writeText(w, http.StatusNotFound, failBody)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		writeText(w, http.StatusNotFound, failBody)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	if downloadName != "" {
		w.Header().Set("Content-Disposition", attachmentDisposition(downloadName))
	}
	w.Header().Set("Content-Type", MimeFrom(res.Name, g.extraMime))
	http.ServeContent(w, r, res.Name, fi.ModTime(), f)
}
