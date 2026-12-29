// Package aetherupload is a Go port of the aetherupload-webman plugin:
// chunked large-file upload with resumable transfer, instant upload
// (秒传), md5 integrity verification, resource groups, optional Redis-based
// instant completion, optional S3-compatible object storage, and
// display/download handlers with X-Accel-Redirect and presigned URL support.
//
// The kernel is framework-agnostic. Service.Handler / Service.Mount expose
// standard net/http handlers usable with any router that accepts them; the
// individual Preprocess, SaveChunk, Display and Download methods are exported
// for routers with their own path-parameter conventions.
package aetherupload
