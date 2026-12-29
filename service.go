package aetherupload

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const tempLockStripes = 64

// Service is the framework-agnostic upload kernel. It holds immutable
// configuration; per-request group snapshots are local values, so concurrent
// requests never share mutable state.
type Service struct {
	cfg       Config
	basePath  string
	tempLocks [tempLockStripes]sync.Mutex
}

// New normalizes the configuration (zero values get shipped defaults) and
// creates a Service rooted at cfg.BasePath (defaults to the working directory).
func New(cfg Config) *Service {
	cfg = normalizeConfig(cfg)
	base := cfg.BasePath
	if base == "" {
		if wd, err := os.Getwd(); err == nil {
			base = wd
		}
	}
	return &Service{cfg: cfg, basePath: base}
}

// Config returns a deep copy of the normalized configuration.
func (s *Service) Config() Config { return cloneConfig(s.cfg) }

func cloneConfig(c Config) Config {
	c.ForbiddenExtensions = append([]string(nil), c.ForbiddenExtensions...)
	if c.ExtraMimeTypes != nil {
		extra := make(map[string]string, len(c.ExtraMimeTypes))
		for k, v := range c.ExtraMimeTypes {
			extra[k] = v
		}
		c.ExtraMimeTypes = extra
	}
	if c.Groups != nil {
		groups := make(map[string]GroupConfig, len(c.Groups))
		for name, g := range c.Groups {
			g.ResourceExtensions = append([]string(nil), g.ResourceExtensions...)
			groups[name] = g
		}
		c.Groups = groups
	}
	c.MiddlewarePreprocess = append([]Middleware(nil), c.MiddlewarePreprocess...)
	c.MiddlewareUploading = append([]Middleware(nil), c.MiddlewareUploading...)
	c.MiddlewareDisplay = append([]Middleware(nil), c.MiddlewareDisplay...)
	c.MiddlewareDownload = append([]Middleware(nil), c.MiddlewareDownload...)
	return c
}

// lockTemp returns an unlock func for the striped mutex guarding one temp upload.
func (s *Service) lockTemp(name string) func() {
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	mu := &s.tempLocks[h%uint32(len(s.tempLocks))]
	mu.Lock()
	return mu.Unlock
}

// BasePath returns the resolved base directory.
func (s *Service) BasePath() string { return s.basePath }

// groupSettings is the per-request snapshot of top-level + group config.
type groupSettings struct {
	svc                       *Service
	name                      string
	groupDir                  string
	maxSize                   int64
	allowedExtensions         []string
	forbiddenExtensions       []string
	eventBeforeUploadComplete bool
	eventUploadComplete       bool
	basePath                  string
	rootDir                   string
	chunkSize                 int64
	subdirRule                string
	instantCompletion         bool
	laxMode                   bool
	xAccelRedirect            bool
	extraMime                 map[string]string
}

func (s *Service) resolveGroup(name string) (*groupSettings, error) {
	if name == "" || strings.Contains(name, "_") {
		return nil, errInvalidOperation
	}
	g, ok := s.cfg.Groups[name]
	if !ok {
		return nil, errInvalidOperation
	}
	return &groupSettings{
		svc:                       s,
		name:                      name,
		groupDir:                  g.GroupDir,
		maxSize:                   g.ResourceMaxsize,
		allowedExtensions:         g.ResourceExtensions,
		forbiddenExtensions:       s.cfg.ForbiddenExtensions,
		eventBeforeUploadComplete: g.EventBeforeUploadComplete,
		eventUploadComplete:       g.EventUploadComplete,
		basePath:                  s.basePath,
		rootDir:                   s.cfg.RootDir,
		chunkSize:                 s.cfg.ChunkSize,
		subdirRule:                s.cfg.ResourceSubdirRule,
		instantCompletion:         s.cfg.InstantCompletion,
		laxMode:                   s.cfg.LaxMode,
		xAccelRedirect:            s.cfg.XAccelRedirect,
		extraMime:                 s.cfg.ExtraMimeTypes,
	}, nil
}

func (s *Service) emit(event string, payload any) {
	if s.cfg.EventHandler != nil {
		s.cfg.EventHandler(event, payload)
	}
}

func (s *Service) rootPath() string {
	return filepath.Join(s.basePath, s.cfg.RootDir)
}
