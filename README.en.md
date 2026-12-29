# aetherupload-go

[中文](README.md) · [English](README.en.md)

**Current version: v1.0.2** (authoritative: [Releases](https://github.com/erikwang2013/aetherupload-go/releases))

> Chunked large-file upload library written in Go — a Go port of [aetherupload-webman](https://github.com/erikwang2013/aetherupload-webman).
> Standard library only, zero third-party dependencies · Go 1.24

## Overview

Uploading large files directly from the browser runs into three problems: files larger than `post_max_size` cannot be sent; a dropped connection means starting over; and the same file gets transferred again and again. AetherUpload's approach: slice the file in the browser, append each chunk to a temporary file on the server, and name the final file by the md5 of its content. **Upload, resumable transfer, instant upload (秒传), deduplication and integrity verification** all share one mechanism — the whole file is never held in memory, and no database is required.

`aetherupload-go` ports the server kernel and front-end script of the original PHP plugin:

- **Chunked upload / resume** — chunks are appended in `chunk_index` order; duplicate chunks are skipped idempotently; a gap reports an error without discarding progress; weak-network retries work.
- **Instant completion (秒传)** — when enabled, `resource_hash` is looked up in Redis; a hit returns the existing `savedPath` and no chunk is uploaded.
- **Integrity verification** — before the final chunk is published, the whole file's md5 is recomputed and compared with the client hash (`lax_mode` disables this); the MIME type is re-checked against the extension whitelist.
- **Resource groups** — independent size limits, extension whitelists, directories and event switches per group.
- **Storage drivers** — local disk by default; optional S3-compatible object storage (built-in SigV4 signing, PUT / multipart / HEAD / DELETE, 302 presigned URLs).
- **Display & download** — `display` serves inline, `download` serves as attachment; inline-executable extensions (`svg/html/js`, etc.) are forced to download; `X-Content-Type-Options: nosniff`; optional nginx `X-Accel-Redirect` delivery.
- **Localization** — built-in Chinese and English error messages (`locale` parameter).
- **Events** — `aetherupload.before_upload_complete` / `aetherupload.upload_complete`.
- **Maintenance commands** — `groups` creates directories, `build` rebuilds the instant-completion index from disk, `clean` removes stale temp files by mtime, `publish` copies the front-end script.
- **HTTP integration** — `Handler()` / `Mount(mux)` provide standard `net/http` handlers usable with any router that accepts `http.Handler` (chi, gin.WrapH, echo.WrapHandler, …); or call `Preprocess` / `SaveChunk` / `Display` / `Download` directly.

## Installation

```bash
go get github.com/erikwang2013/aetherupload-go
```

## Quick start

```go
package main

import (
	"log"
	"net/http"
	"os"

	aetherupload "github.com/erikwang2013/aetherupload-go"
)

func main() {
	svc := aetherupload.New(aetherupload.Config{
		BasePath:          "/var/www/app", // project root (storage dirs are relative to it)
		InstantCompletion: true,
		Redis:             aetherupload.NewRedisClient("127.0.0.1:6379", "", 0),
	})

	// Create root_dir, _header and every group directory (equivalent to aetherupload:groups; required)
	if code := svc.ListGroups(os.Stdout); code != 0 {
		os.Exit(code)
	}

	mux := http.NewServeMux()
	svc.Mount(mux) // registers the 4 routes

	// Front-end script: served from embedded assets (or use svc.Publish to write to public/ for a static server)
	mux.Handle("/vendor/aetherupload/js/", aetherupload.AssetHandler())

	log.Fatal(http.ListenAndServe(":8080", mux))
}
```

When `BasePath` is empty the working directory is used. Every zero-value config field falls back to the same default as the original plugin (see `DefaultConfig()`).

### Using with other frameworks

`svc.Handler()` is a standard `http.Handler`:

```go
// chi
r.Handle("/aetherupload/*", svc.Handler())

// gin
r.Any("/aetherupload/*any", gin.WrapH(svc.Handler()))

// echo
e.Any("/aetherupload/*", echo.WrapHandler(svc.Handler()))
```

If your router uses its own path-parameter syntax, call the methods directly:

```go
svc.Preprocess   // POST
svc.SaveChunk    // POST
svc.Display(w, r, uri)
svc.Download(w, r, uri, newName)
```

Per-route middleware is configured through `Config.MiddlewarePreprocess / MiddlewareUploading / MiddlewareDisplay / MiddlewareDownload` (`[]aetherupload.Middleware`) and applied by `Mount`.

## Configuration

`Config`'s JSON fields match the original plugin's `config/aetherupload.php`, so it can be loaded directly from JSON (see `config.example.json`):

| Key | Default | Description |
|---|---|---|
| `instant_completion` | `false` | Enable instant upload (requires `Redis`) |
| `resource_redis_expire` | `604800` | Instant-completion record TTL (seconds) |
| `root_dir` | `storage/app/aetherupload` | Upload root directory (relative to `base_path`) |
| `chunk_size` | `1000000` | Chunk size (bytes); must be below the server upload limit |
| `resource_subdir_rule` | `month` | Subdirectory rule: `year` / `month` / `date` / `const` |
| `forbidden_extensions` | 22 dangerous extensions | Global blacklist |
| `extra_mime_types` | `{}` | Extra MIME mappings, e.g. `{"psd":"image/vnd.adobe.photoshop"}` |
| `route_preprocess` / `route_uploading` / `route_display` / `route_download` | `/aetherupload/*` | The four route paths |
| `lax_mode` | `false` | Lax mode: skip md5 verification (also gives up integrity and instant completion) |
| `x_accel_redirect` | `false` | Delegate delivery to nginx `X-Accel-Redirect` (local driver only) |
| `storage.driver` | `local` | `local` or `s3` |
| `storage.s3.*` | see example | `endpoint/region/bucket/access_key/secret_key/path_style/prefix/multipart_threshold/payload_signing` |
| `groups.<name>` | `file` group | `group_dir`, `resource_maxsize` (0 = unlimited), `resource_extensions`, two event switches |
| `base_path` | current directory | Project root |

The same fields can be used in Go struct literals; `Redis`, `StorageOverride`, `EventHandler` and the four `Middleware*` fields are injected in code and ignored by JSON.

## HTTP API

The client script (`aetherupload-all.js`) speaks the same protocol as the original plugin.

### `POST {route_preprocess}`

Form fields: `resource_name`, `resource_size`, `group`, `resource_hash` (may be empty but must be present), `locale`.

```json
{
  "error": 0,
  "chunkSize": 1000000,
  "groupSubDir": "202612",
  "resourceTempBaseName": "9f3a1c2b4d5e6f70",
  "resourceExt": "gif",
  "savedPath": ""
}
```

On an instant-completion hit `savedPath` is non-empty and the client uploads no chunks. On failure `error` is a localized message (HTTP status is still 200).

### `POST {route_uploading}` (multipart/form-data)

Fields: `resource_chunk` (file), `resource_ext`, `chunk_total`, `chunk_index` (starts at 1), `resource_temp_basename`, `group`, `group_subdir`, `resource_hash`, `locale`.

```json
{"error": 0, "savedPath": ""}
```

After the final chunk succeeds, `savedPath` is `<group>_<groupSubDir>_<md5>.<ext>`.

### `GET {route_display}/{uri}`

Serves the resource inline; `svg/svgz/html/htm/xml/xhtml/xht/xsl/js/mjs` are forced to download as attachments. The S3 driver returns a 302 to a presigned URL; with `x_accel_redirect=true` it returns `X-Accel-Redirect: /internal-aetherupload/<group_dir>/<subdir>/<name>` (nginx's `alias` should point at `root_dir`).

```nginx
location /internal-aetherupload/ {
    internal;
    alias /var/www/app/storage/app/aetherupload/;
}
```

### `GET {route_download}/{uri}/{newName}`

Attachment download with optional renaming (`newName` is sanitized and combined with the original extension). Supports S3 302 and X-Accel the same way.

## Front-end script

`assets/js/` embeds the original plugin's `aetherupload-all.js`, `aetherupload-core.js` and pet assets:

- Option 1: `http.Handle("/vendor/aetherupload/js/", aetherupload.AssetHandler())` serves them straight from the Go process, no disk copy needed.
- Option 2: `svc.Publish(os.Stdout)` copies them to `{base_path}/public/vendor/aetherupload/js` (existing files are not overwritten).

Include `<script src="/vendor/aetherupload/js/aetherupload-all.js"></script>` in the page and call `aetherupload(this).setGroup('file').upload()` exactly as with the original plugin.

## Instant upload (Redis)

Implement the `aetherupload.Redis` interface for `Config.Redis`; built in:

- `NewMemoryRedis()` — in-process implementation for tests / single-process use (sweeps expired keys periodically on writes).
- `NewRedisClient(addr, password, db)` — standard-library-only RESP2 client supporting `GET / SETEX / DEL / EXISTS / KEYS / HGET / HEXISTS / HDEL`; reuses one connection (reconnects once on a broken connection, commands are serialized) and implements `RedisScanner` (`SCAN` batches) for `BuildRedisHashes`.

The record layout matches the original plugin: each record has its own key `aetherupload:resource:<group>_<hash>` (with its own TTL), reads fall back to the legacy single hash `aetherupload_resource`, and `BuildRedisHashes` clears both layouts before rebuilding from disk. When `Redis` is nil, instant completion is silently skipped and everything else keeps working.

## Object storage (S3-compatible)

```go
aetherupload.Config{
	Storage: aetherupload.StorageConfig{
		Driver: "s3",
		S3: aetherupload.S3Config{
			Endpoint:       "http://127.0.0.1:9000", // empty = AWS default derived from region
			Region:         "us-east-1",
			Bucket:         "uploads",
			AccessKey:      "minioadmin",
			SecretKey:      "minioadmin",
			PathStyle:      aetherupload.BoolPtr(true), // usually true for self-hosted
			Prefix:         "up/",
			PayloadSigning: "hash", // set "unsigned" for Huawei Cloud OBS etc.
		},
	},
}
```

- Object key: `{prefix}{group_dir}/{subdir}/{name}`; `root_dir` never leaks into the bucket.
- Files above `multipart_threshold` (default 100MB) use multipart upload with fixed 64MB parts; failures abort automatically.
- Chunk staging and `groups/build/clean` still operate on local disk; `x_accel_redirect` applies to the local driver only.
- Read path: `display` / `download` return a 302 to a 5-minute presigned URL while preserving `Content-Disposition` overrides and the inline blacklist.
- The built-in SigV4 implementation is anchored to the official AWS test vectors (see tests).

## Events

Enable `event_before_upload_complete` / `event_upload_complete` on a group and set `Config.EventHandler`:

```go
svc := aetherupload.New(aetherupload.Config{
	EventHandler: func(event string, payload any) {
		switch event {
		case aetherupload.EventBeforeUploadComplete:
			partial := payload.(*aetherupload.PartialResource)
			_ = partial
		case aetherupload.EventUploadComplete:
			resource := payload.(*aetherupload.Resource)
			_ = resource
		}
	},
})
```

## Console commands

```go
var buf bytes.Buffer
svc.ListGroups(&buf)            // create directories and list groups
svc.BuildRedisHashes(&buf)      // rebuild the instant-completion index from disk
svc.CleanUpDirectory(&buf, 2)   // remove .part and _header files older than N days
svc.Publish(&buf)               // publish the front-end script
```

Or use the bundled CLI:

```bash
go run ./cmd/aetherupload -config config.example.json -base /var/www/app -redis 127.0.0.1:6379 groups
go run ./cmd/aetherupload -config config.example.json -base /var/www/app -redis 127.0.0.1:6379 build
go run ./cmd/aetherupload -config config.example.json -base /var/www/app clean 2
go run ./cmd/aetherupload -config config.example.json -base /var/www/app publish
```

> When `-config` is omitted the built-in defaults are used; flags must come before the subcommand.

## Security boundaries

- Client-controlled path components (`group_subdir` / `resource_temp_basename` / `resource_ext` / `resource_hash`) are checked against a whitelist regex and capped at 64 bytes; `_` is not allowed in group names or subdirectories (the three-part `savedPath` is split on `_`).
- Request body limits: 1 MiB for `preprocess` and `chunk_size + 1 MiB` for `uploading`; oversized bodies are rejected before parsing or spooling temp files.
- `savedPath` decoding validates all three parts against traversal; `display` / `download` return 404 when `uri` contains CRLF or other illegal characters.
- Size is enforced incrementally during upload (before each chunk is appended, `written + this chunk` is checked) so oversized files cannot fill the disk.
- The final chunk re-checks the MIME type (mapping from the original plugin plus `extra_mime_types`) and requires the detected type to match the declared extension (same-MIME aliases such as jpg/jpeg pass); even with an empty whitelist, executable extensions (`php/phtml/jsp/asp/cgi/sh/...`) are hard-rejected.
- The instant-completion index always uses the server-computed md5 as its key, even in lax mode (`lax_mode`); a client-supplied `resource_hash` is never trusted for indexing.
- `download` renames are sanitized for control characters, quotes and slashes, preventing response-header injection.
- Total chunk count is capped at 10000; chunks for the same temp upload are serialized by a per-name lock; invalid or gapped chunks report an error without clearing progress, while verification failures clean up the `.part` file and header.
- `X-Content-Type-Options: nosniff` is returned on every response.

### Deployment notes

Every `preprocess` request creates one empty `.part` file and one `_header` file, and the library has no built-in quota. For public deployments, add auth or rate-limiting through `MiddlewarePreprocess` and run `CleanUpDirectory` on a schedule (e.g. daily cron) to remove orphaned temp files:

```go
svcCfg.MiddlewarePreprocess = []aetherupload.Middleware{rateLimit} // your rate-limit/auth middleware
```

## Project layout

```text
aetherupload-go/
├── doc.go / service.go            Service facade and per-request group snapshot
├── config.go                      Config and default normalization
├── upload.go                      preprocess / uploading business logic
├── display.go                     display / download, X-Accel / presigning
├── partial.go / header.go / resource.go   partial file, header, completed resource
├── saved_path.go / util.go        three-part path codec and helpers
├── mime_types.go / detect_mime.go MIME mapping and file type detection
├── storage.go / s3.go / s3_storage.go / sigv4.go  local and S3 storage drivers, SigV4 signing
├── redis.go / redis_saved_path.go / redis_resp.go   instant index, memory Redis, RESP client
├── console.go / assets.go         groups/build/clean/publish and embedded assets
├── http.go                        Handler / Mount and middleware
├── cmd/aetherupload/              CLI entry point
├── VERSION / CHANGELOG.md         version number and change log
├── assets/js/                     embedded front-end script and pet assets
└── *_test.go                      unit tests (including official AWS SigV4 vectors)
```

## Testing

```bash
go test ./...
go test -race ./...
```

## License

Project code is licensed under the [MIT License](LICENSE). Ported from `erikwang2013/aetherupload-webman`.

<!-- assets-license:start -->
## Visual Assets License

The project pet ("以太兽" / Aether Beast), images, icons and expression forms (including `assets/js/aetherupload-pet.svg` and the SVGs under `assets/js/pet-expressions/`) are **not open-source assets**; all rights are reserved by the author. No copying, modification, redistribution, public transmission or commercial use is permitted without prior written permission. Commercial licensing: **erik@erik.xyz**. See [ASSETS-LICENSE.md](ASSETS-LICENSE.md).

> Code follows the repository root `LICENSE`; third-party material (including the third-party scripts bundled in `aetherupload-all.js` / `aetherupload-core.js`) remains under its original license.
<!-- assets-license:end -->
