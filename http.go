package aetherupload

import (
	"encoding/json"
	"net/http"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) withMiddleware(h http.Handler, mws []Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		if mws[i] != nil {
			h = mws[i](h)
		}
	}
	return h
}

// Mount registers the four routes on a net/http ServeMux (Go 1.22+ patterns).
func (s *Service) Mount(mux *http.ServeMux) {
	mux.Handle("POST "+s.cfg.RoutePreprocess,
		s.withMiddleware(http.HandlerFunc(s.Preprocess), s.cfg.MiddlewarePreprocess))
	mux.Handle("POST "+s.cfg.RouteUploading,
		s.withMiddleware(http.HandlerFunc(s.SaveChunk), s.cfg.MiddlewareUploading))
	mux.Handle("GET "+s.cfg.RouteDisplay+"/{uri}",
		s.withMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.Display(w, r, r.PathValue("uri"))
		}), s.cfg.MiddlewareDisplay))
	mux.Handle("GET "+s.cfg.RouteDownload+"/{uri}/{newName}",
		s.withMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.Download(w, r, r.PathValue("uri"), r.PathValue("newName"))
		}), s.cfg.MiddlewareDownload))
	mux.Handle("GET "+s.cfg.RouteDownload+"/{uri}",
		s.withMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.Download(w, r, r.PathValue("uri"), "")
		}), s.cfg.MiddlewareDownload))
}

// Handler returns a self-contained http.Handler dispatching the four routes,
// suitable for any router that accepts a standard library handler (chi,
// gin.WrapH, echo.WrapHandler, ...).
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	s.Mount(mux)
	return mux
}
