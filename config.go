package aetherupload

import "net/http"

// Middleware wraps an HTTP handler, matching the per-route middleware arrays
// of the reference configuration.
type Middleware func(http.Handler) http.Handler

// S3Config configures the S3-compatible object storage driver.
type S3Config struct {
	Endpoint           string `json:"endpoint"`
	Region             string `json:"region"`
	Bucket             string `json:"bucket"`
	AccessKey          string `json:"access_key"`
	SecretKey          string `json:"secret_key"`
	PathStyle          *bool  `json:"path_style"` // nil means true (self-hosted friendly)
	Prefix             string `json:"prefix"`
	MultipartThreshold int64  `json:"multipart_threshold"`
	PayloadSigning     string `json:"payload_signing"` // hash (default) | unsigned
}

// BoolPtr is a helper for the *bool PathStyle field.
func BoolPtr(v bool) *bool { return &v }

// StorageConfig selects the storage driver (local | s3).
type StorageConfig struct {
	Driver string   `json:"driver"`
	S3     S3Config `json:"s3"`
}

// GroupConfig is the per-group upload policy.
type GroupConfig struct {
	GroupDir                  string   `json:"group_dir"`
	ResourceMaxsize           int64    `json:"resource_maxsize"` // 0 means unlimited
	ResourceExtensions        []string `json:"resource_extensions"`
	EventBeforeUploadComplete bool     `json:"event_before_upload_complete"`
	EventUploadComplete       bool     `json:"event_upload_complete"`
}

// Config is the full plugin configuration. Zero values fall back to the
// shipped defaults in New. JSON tags mirror the reference config keys.
type Config struct {
	InstantCompletion   bool                   `json:"instant_completion"`
	ResourceRedisExpire int                    `json:"resource_redis_expire"` // seconds
	RootDir             string                 `json:"root_dir"`
	ChunkSize           int64                  `json:"chunk_size"`
	ResourceSubdirRule  string                 `json:"resource_subdir_rule"` // year | month | date | const
	ForbiddenExtensions []string               `json:"forbidden_extensions"`
	ExtraMimeTypes      map[string]string      `json:"extra_mime_types"`
	RoutePreprocess     string                 `json:"route_preprocess"`
	RouteUploading      string                 `json:"route_uploading"`
	RouteDisplay        string                 `json:"route_display"`
	RouteDownload       string                 `json:"route_download"`
	LaxMode             bool                   `json:"lax_mode"`
	XAccelRedirect      bool                   `json:"x_accel_redirect"`
	Storage             StorageConfig          `json:"storage"`
	Groups              map[string]GroupConfig `json:"groups"`
	BasePath            string                 `json:"base_path"`

	MiddlewarePreprocess []Middleware `json:"-"`
	MiddlewareUploading  []Middleware `json:"-"`
	MiddlewareDisplay    []Middleware `json:"-"`
	MiddlewareDownload   []Middleware `json:"-"`

	// Redis enables instant completion. Nil disables it without affecting other paths.
	Redis Redis `json:"-"`
	// StorageOverride injects a custom Storage driver (mainly tests / custom backends).
	StorageOverride Storage `json:"-"`
	// EventHandler receives aetherupload.before_upload_complete / upload_complete
	// when the group enables the corresponding flag.
	EventHandler func(event string, payload any) `json:"-"`
}

const (
	EventBeforeUploadComplete = "aetherupload.before_upload_complete"
	EventUploadComplete       = "aetherupload.upload_complete"
)

var defaultForbiddenExtensions = []string{
	"php", "part", "html", "shtml", "htm", "shtm", "xhtml", "xml", "js", "jsp",
	"asp", "java", "py", "sh", "bat", "exe", "dll", "cgi", "htaccess", "reg",
	"aspx", "vbs",
}

var defaultFileExtensions = []string{
	"jpg", "jpeg", "png", "gif", "webp", "bmp", "svg", "pdf", "doc", "docx",
	"xls", "xlsx", "ppt", "pptx", "txt", "zip", "rar", "7z", "mp4", "mp3", "wav",
}

func defaultGroups() map[string]GroupConfig {
	return map[string]GroupConfig{
		"file": {
			GroupDir:           "file",
			ResourceMaxsize:    104857600,
			ResourceExtensions: append([]string(nil), defaultFileExtensions...),
		},
	}
}

// DefaultConfig returns the shipped configuration, matching the reference config.
func DefaultConfig() Config {
	return normalizeConfig(Config{})
}

func normalizeConfig(c Config) Config {
	if c.RootDir == "" {
		c.RootDir = "storage/app/aetherupload"
	}
	if c.ChunkSize == 0 {
		c.ChunkSize = 1000000
	}
	if c.ResourceRedisExpire == 0 {
		c.ResourceRedisExpire = 604800
	}
	if c.ResourceSubdirRule == "" {
		c.ResourceSubdirRule = "month"
	}
	if c.ForbiddenExtensions == nil {
		c.ForbiddenExtensions = append([]string(nil), defaultForbiddenExtensions...)
	} else {
		c.ForbiddenExtensions = append([]string(nil), c.ForbiddenExtensions...)
	}
	if c.ExtraMimeTypes == nil {
		c.ExtraMimeTypes = map[string]string{}
	} else {
		extra := make(map[string]string, len(c.ExtraMimeTypes))
		for k, v := range c.ExtraMimeTypes {
			extra[k] = v
		}
		c.ExtraMimeTypes = extra
	}
	if c.RoutePreprocess == "" {
		c.RoutePreprocess = "/aetherupload/preprocess"
	}
	if c.RouteUploading == "" {
		c.RouteUploading = "/aetherupload/uploading"
	}
	if c.RouteDisplay == "" {
		c.RouteDisplay = "/aetherupload/display"
	}
	if c.RouteDownload == "" {
		c.RouteDownload = "/aetherupload/download"
	}
	c.RoutePreprocess = ensureLeadingSlash(c.RoutePreprocess)
	c.RouteUploading = ensureLeadingSlash(c.RouteUploading)
	c.RouteDisplay = ensureLeadingSlash(c.RouteDisplay)
	c.RouteDownload = ensureLeadingSlash(c.RouteDownload)

	if c.Storage.Driver == "" {
		c.Storage.Driver = "local"
	}
	if c.Storage.S3.Region == "" {
		c.Storage.S3.Region = "us-east-1"
	}
	if c.Storage.S3.MultipartThreshold == 0 {
		c.Storage.S3.MultipartThreshold = 104857600
	}
	if c.Storage.S3.PayloadSigning == "" {
		c.Storage.S3.PayloadSigning = "hash"
	}

	if c.Groups == nil {
		c.Groups = defaultGroups()
	} else {
		groups := make(map[string]GroupConfig, len(c.Groups))
		for name, g := range c.Groups {
			if g.GroupDir == "" {
				g.GroupDir = name
			}
			g.ResourceExtensions = append([]string(nil), g.ResourceExtensions...)
			groups[name] = g
		}
		c.Groups = groups
	}

	return c
}

func ensureLeadingSlash(p string) string {
	if len(p) == 0 || p[0] != '/' {
		p = "/" + p
	}
	for len(p) > 1 && p[len(p)-1] == '/' {
		p = p[:len(p)-1]
	}
	return p
}
