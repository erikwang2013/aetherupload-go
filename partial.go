package aetherupload

import (
	"crypto/md5"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// PartialResource is the in-progress upload: an ordered sequence of chunks
// appended into a .part temp file plus a Header recording the chunk index.
type PartialResource struct {
	TempName            string
	Group               string
	GroupDir            string
	GroupSubDir         string
	Header              *Header
	Path                string
	RealPath            string
	MaxSize             int64
	AllowedExtensions   []string
	ForbiddenExtensions []string

	g *groupSettings
}

func newPartialResource(g *groupSettings, tempBaseName, extension, groupSubDir string) *PartialResource {
	p := &PartialResource{
		Group:               g.name,
		GroupDir:            g.groupDir,
		GroupSubDir:         groupSubDir,
		MaxSize:             g.maxSize,
		AllowedExtensions:   g.allowedExtensions,
		ForbiddenExtensions: g.forbiddenExtensions,
		TempName:            GetFileName(tempBaseName, extension),
		g:                   g,
	}
	p.Path = filepath.Join(g.rootDir, p.GroupDir, p.GroupSubDir, p.TempName+".part")
	p.RealPath = filepath.Join(g.basePath, p.Path)
	p.Header = newHeader(g.basePath, g.rootDir, tempBaseName)
	return p
}

// Create builds the subdirectory (parent group dir must already exist) and
// creates the empty .part file.
func (p *PartialResource) Create() error {
	if !p.createGroupSubDir() {
		return errCreateSubfolderFail
	}
	if err := os.WriteFile(p.RealPath, []byte{}, 0644); err != nil {
		return errCreateResourceFail
	}
	return nil
}

func (p *PartialResource) createGroupSubDir() bool {
	groupSubDirPath := p.GetGroupSubDirPath()
	groupDirPath := filepath.Dir(groupSubDirPath)

	if fi, err := os.Stat(groupDirPath); err != nil || !fi.IsDir() {
		return false
	}
	if fi, err := os.Stat(groupSubDirPath); err == nil && fi.IsDir() {
		return true
	}
	if err := os.Mkdir(groupSubDirPath, 0755); err != nil {
		if fi, e := os.Stat(groupSubDirPath); e == nil && fi.IsDir() {
			return true
		}
		return false
	}
	return true
}

// AppendFile appends a chunk file's bytes to the .part file.
func (p *PartialResource) AppendFile(chunkPath string) error {
	src, err := os.Open(chunkPath)
	if err != nil {
		return errUploadError
	}
	defer src.Close()
	return p.AppendReader(src)
}

// AppendReader appends bytes from r to the .part file.
func (p *PartialResource) AppendReader(r io.Reader) error {
	target, err := os.OpenFile(p.RealPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0644)
	if err != nil {
		return errWriteResourceFail
	}
	defer target.Close()
	if _, err := io.Copy(target, r); err != nil {
		return errWriteResourceFail
	}
	return nil
}

// Delete removes the .part file.
func (p *PartialResource) Delete() error {
	if err := os.Remove(p.RealPath); err != nil {
		return errDeleteResourceFail
	}
	return nil
}

// Cleanup removes the .part file and the header file (best effort).
func (p *PartialResource) Cleanup() {
	_ = os.Remove(p.RealPath)
	if p.Header.Exists() {
		_ = p.Header.Delete()
	}
}

// Rename publishes the completed .part file under completeName via the
// configured storage driver (deduplicating when the target exists).
func (p *PartialResource) Rename(completeName string) error {
	st, err := p.g.svc.storage()
	if err != nil {
		return err
	}
	return st.Publish(p.RealPath, p.GroupDir, p.GroupSubDir, completeName)
}

// FilterBySize enforces the group's max size (0 means unlimited).
func (p *PartialResource) FilterBySize(resourceSize int64) error {
	if resourceSize <= 0 || (p.MaxSize != 0 && resourceSize > p.MaxSize) {
		return errInvalidResourceSize
	}
	return nil
}

// FilterByExtension applies the group whitelist (empty means no whitelist)
// and the global forbidden blacklist.
func (p *PartialResource) FilterByExtension(resourceExt string) error {
	if resourceExt == "" ||
		(len(p.AllowedExtensions) != 0 && !containsString(p.AllowedExtensions, resourceExt)) ||
		containsString(p.ForbiddenExtensions, resourceExt) {
		return errInvalidResourceType
	}
	return nil
}

// CheckSize re-checks the final .part file size.
func (p *PartialResource) CheckSize() error {
	fi, err := os.Stat(p.RealPath)
	var size int64
	if err == nil {
		size = fi.Size()
	}
	return p.FilterBySize(size)
}

// CheckMimeType detects the file MIME type and requires its mapped extension
// to pass the extension filters.
func (p *PartialResource) CheckMimeType() error {
	mimeType, err := detectMimeFile(p.RealPath)
	if err != nil || mimeType == "" {
		return errMissingMimetype
	}
	ext, ok := SearchExtensionByMime(mimeType, p.g.extraMime)
	if !ok {
		return errMissingMimetype
	}
	return p.FilterByExtension(ext)
}

// Exists reports whether the .part file exists.
func (p *PartialResource) Exists() bool {
	_, err := os.Stat(p.RealPath)
	return err == nil
}

// CalculateHash returns the lowercase hex md5 of the .part file.
func (p *PartialResource) CalculateHash() (string, error) {
	f, err := os.Open(p.RealPath)
	if err != nil {
		return "", errUploadError
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", errUploadError
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (p *PartialResource) GetPath() string                    { return p.Path }
func (p *PartialResource) GetRealPath() string                { return p.RealPath }
func (p *PartialResource) GetGroupSubDirPath() string         { return p.resourcePath("") }
func (p *PartialResource) GetCompletePath(name string) string { return p.resourcePath(name) }

func (p *PartialResource) resourcePath(name string) string {
	parts := []string{p.g.basePath, p.g.rootDir, p.GroupDir, p.GroupSubDir}
	if name != "" {
		parts = append(parts, name)
	}
	return filepath.Join(parts...)
}

// SetChunkIndex writes the last chunk index to the header file.
func (p *PartialResource) SetChunkIndex(index int) error {
	return p.Header.Write(itoa(index))
}

// ChunkIndex reads the last chunk index from the header file.
func (p *PartialResource) ChunkIndex() (int, error) {
	content, err := p.Header.Read()
	if err != nil {
		return 0, err
	}
	return int(phpInt(strings.TrimSpace(content))), nil
}

// DeleteChunkIndex removes the header file (completed upload).
func (p *PartialResource) DeleteChunkIndex() error {
	return p.Header.Delete()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
