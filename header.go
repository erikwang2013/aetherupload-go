package aetherupload

import (
	"os"
	"path/filepath"
)

// Header is the resume-state file under <root_dir>/_header/<tempBaseName>.
// It stores only the last successfully written chunk index.
type Header struct {
	Name     string
	Path     string
	RealPath string
}

func newHeader(basePath, rootDir, tempBaseName string) *Header {
	h := &Header{Name: tempBaseName}
	h.Path = filepath.Join(rootDir, "_header", tempBaseName)
	h.RealPath = filepath.Join(basePath, h.Path)
	return h
}

// Write replaces the header content with the last chunk index.
func (h *Header) Write(content string) error {
	if err := os.WriteFile(h.RealPath, []byte(content), 0644); err != nil {
		return errWriteHeaderFail
	}
	return nil
}

// Read returns the stored chunk index text.
func (h *Header) Read() (string, error) {
	data, err := os.ReadFile(h.RealPath)
	if err != nil {
		return "", errReadHeaderFail
	}
	return string(data), nil
}

// Delete removes the header file.
func (h *Header) Delete() error {
	if err := os.Remove(h.RealPath); err != nil {
		return errDeleteHeaderFail
	}
	return nil
}

// Exists reports whether the header file is present.
func (h *Header) Exists() bool {
	_, err := os.Stat(h.RealPath)
	return err == nil
}
