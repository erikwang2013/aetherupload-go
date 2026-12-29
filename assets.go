package aetherupload

import (
	"embed"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

//go:embed assets/js
var assetsFS embed.FS

// AssetHandler serves the embedded front-end assets. Mount it at
// /vendor/aetherupload/js/ (the JS defaults already point there). Directory
// paths return 404 so the asset list is not enumerable.
func AssetHandler() http.Handler {
	sub, err := fs.Sub(assetsFS, "assets/js")
	if err != nil {
		return http.NotFoundHandler()
	}
	files := http.FileServer(http.FS(sub))
	return http.StripPrefix("/vendor/aetherupload/js/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	}))
}

// Publish copies the embedded front-end assets into
// {base_path}/public/vendor/aetherupload/js without overwriting existing files.
func (s *Service) Publish(w io.Writer) int {
	dest := filepath.Join(s.basePath, "public", "vendor", "aetherupload", "js")
	if err := copyEmbeddedDir("assets/js", dest); err != nil {
		writeLine(w, "Error: %s", err.Error())
		return 1
	}
	writeLine(w, "assets       → %s", dest)
	writeLine(w, "Done.")
	return 0
}

func copyEmbeddedDir(srcRoot, dest string) error {
	return fs.WalkDir(assetsFS, srcRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, srcRoot), "/")
		target := dest
		if rel != "" {
			target = filepath.Join(dest, filepath.FromSlash(rel))
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if _, err := os.Stat(target); err == nil {
			return nil
		}
		data, err := fs.ReadFile(assetsFS, p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0644)
	})
}
