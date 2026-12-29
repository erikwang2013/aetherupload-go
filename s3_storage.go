package aetherupload

import (
	"fmt"
	"os"
)

// s3Storage adapts s3Client to the Storage interface.
type s3Storage struct {
	client *s3Client
}

func newS3Storage(cfg S3Config) (*s3Storage, error) {
	c, err := newS3Client(cfg, nil)
	if err != nil {
		return nil, err
	}
	return &s3Storage{client: c}, nil
}

func (s *s3Storage) Publish(localPath, groupDir, groupSubDir, name string) error {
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

func (s *s3Storage) Exists(groupDir, groupSubDir, name string) (bool, error) {
	return s.client.Head(s.client.Key(groupDir, groupSubDir, name))
}

func (s *s3Storage) Delete(groupDir, groupSubDir, name string) error {
	return s.client.Delete(s.client.Key(groupDir, groupSubDir, name))
}

func (s *s3Storage) URL(groupDir, groupSubDir, name string, responseParams map[string]string) (string, bool) {
	return s.client.Presign(s.client.Key(groupDir, groupSubDir, name), responseParams), true
}
