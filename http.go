package aetherupload

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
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
// It returns an error instead of panicking when the configured routes are
// invalid or collide.
func (s *Service) Mount(mux *http.ServeMux) error {
	if err := validateRoutes([4]string{
		s.cfg.RoutePreprocess, s.cfg.RouteUploading, s.cfg.RouteDisplay, s.cfg.RouteDownload,
	}); err != nil {
		return err
	}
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
	return nil
}

var routeNames = [4]string{"route_preprocess", "route_uploading", "route_display", "route_download"}

func validateRoutes(routes [4]string) error {
	seen := make(map[string]string, len(routes))
	for i, route := range routes {
		if route == "" || route == "/" || !strings.HasPrefix(route, "/") ||
			strings.ContainsAny(route, "{} \t\r\n") {
			return fmt.Errorf("invalid %s %q", routeNames[i], route)
		}
		if prev, ok := seen[route]; ok {
			return fmt.Errorf("%s conflicts with %s (%q)", routeNames[i], prev, route)
		}
		seen[route] = routeNames[i]
	}
	return nil
}

// Handler returns a self-contained http.Handler dispatching the four routes,
// suitable for any router that accepts a standard library handler (chi,
// gin.WrapH, echo.WrapHandler, ...). If the configured routes are invalid the
// returned handler responds 500 with the configuration error.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	if err := s.Mount(mux); err != nil {
		msg := "aetherupload: " + err.Error()
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, msg, http.StatusInternalServerError)
		})
	}
	return mux
}
