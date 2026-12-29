package aetherupload

import (
	"fmt"
	"os"
	"path/filepath"
)

// Storage handles only completed resources; chunk staging always stays local.
type Storage interface {
	Publish(localPath, groupDir, groupSubDir, name string) error
	Exists(groupDir, groupSubDir, name string) (bool, error)
	Delete(groupDir, groupSubDir, name string) error
	URL(groupDir, groupSubDir, name string, responseParams map[string]string) (string, bool)
}

// LocalStorage keeps completed files on local disk (the default driver).
type LocalStorage struct {
	BasePath string
	RootDir  string
}

func (l *LocalStorage) fullPath(groupDir, groupSubDir, name string) string {
	return filepath.Join(l.BasePath, l.RootDir, groupDir, groupSubDir, name)
}

// Publish moves the temp file into place; if the target already exists the
// temp file is discarded (same-hash deduplication).
func (l *LocalStorage) Publish(localPath, groupDir, groupSubDir, name string) error {
	dest := l.fullPath(groupDir, groupSubDir, name)
	if _, err := os.Stat(dest); err == nil {
		if err := os.Remove(localPath); err != nil {
			return errDeleteResourceFail
		}
		return nil
	}
	if err := os.Rename(localPath, dest); err != nil {
		return errRenameResourceFail
	}
	return nil
}

// Exists reports whether the completed file exists.
func (l *LocalStorage) Exists(groupDir, groupSubDir, name string) (bool, error) {
	_, err := os.Stat(l.fullPath(groupDir, groupSubDir, name))
	return err == nil, nil
}

// Delete removes the completed file.
func (l *LocalStorage) Delete(groupDir, groupSubDir, name string) error {
	if err := os.Remove(l.fullPath(groupDir, groupSubDir, name)); err != nil {
		return errDeleteResourceFail
	}
	return nil
}

// URL always returns false for local storage (files are served directly).
func (l *LocalStorage) URL(groupDir, groupSubDir, name string, responseParams map[string]string) (string, bool) {
	return "", false
}

func (s *Service) storage() (Storage, error) {
	if s.cfg.StorageOverride != nil {
		return s.cfg.StorageOverride, nil
	}
	switch s.cfg.Storage.Driver {
	case "", "local":
		return &LocalStorage{BasePath: s.basePath, RootDir: s.cfg.RootDir}, nil
	case "s3":
		return newS3Storage(s.cfg.Storage.S3)
	default:
		return nil, fmt.Errorf("Unknown storage driver '%s', expected 'local' or 's3'", s.cfg.Storage.Driver)
	}
}
