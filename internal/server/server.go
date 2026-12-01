// Package server wires HTTP routes, identity, caching, audit logging and
// security headers around the loader and renderer.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"google.golang.org/api/idtoken"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/render"
)

type Options struct {
	CacheTTL time.Duration
	// IAPAudience, when set, requires a valid Identity-Aware Proxy JWT on every
	// request except health checks. Format: /projects/NUM/global/backendServices/ID
	// or /projects/NUM/apps/PROJECT_ID. Empty means local dev mode (no auth).
	IAPAudience string
}

type Server struct {
	opts   Options
	cache  *cache
	render *render.Renderer
	log    *slog.Logger
	mux    *http.ServeMux
}

func New(opts Options, load func(context.Context) []model.Secret, r *render.Renderer, log *slog.Logger) *Server {
	s := &Server{
		opts:   opts,
		cache:  newCache(opts.CacheTTL, load),
		render: r,
		log:    log,
		mux:    http.NewServeMux(),
	}
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /readyz", s.readyz)
	s.mux.Handle("GET /static/", s.auth(http.StripPrefix("/static/", http.FileServerFS(render.Static()))))
	s.mux.Handle("GET /{$}", s.auth(http.HandlerFunc(s.page)))
	s.mux.Handle("POST /refresh", s.auth(http.HandlerFunc(s.refresh)))
	s.mux.Handle("POST /api/reveal", s.auth(http.HandlerFunc(s.reveal)))
	return s
}

// Warm loads the cache once so /readyz turns green before traffic arrives.
func (s *Server) Warm(ctx context.Context) { s.cache.get(ctx, false) }

func (s *Server) Handler() http.Handler { return securityHeaders(s.mux) }

type ctxKey struct{}

func userFrom(ctx context.Context) string {
	u, _ := ctx.Value(ctxKey{}).(string)
	return u
}

// auth verifies the IAP JWT when an audience is configured; otherwise it tags
// the request as local dev.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := "local-dev"
		if s.opts.IAPAudience != "" {
			tok := r.Header.Get("X-Goog-IAP-JWT-Assertion")
			p, err := idtoken.Validate(r.Context(), tok, s.opts.IAPAudience)
			if tok == "" || err != nil {
				s.log.Warn("auth rejected", "path", r.URL.Path, "remote", r.RemoteAddr)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			email, _ := p.Claims["email"].(string)
			user = email
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	})
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	secrets, at := s.cache.get(r.Context(), false)
	// TODO(milestone 3): filter secrets by the user's IAM permissions.
	var buf bytes.Buffer
	if err := s.render.Page(&buf, model.BuildPage(secrets, at, userFrom(r.Context()))); err != nil {
		s.log.Error("render failed", "err", err)
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	s.cache.get(r.Context(), true)
	s.log.Info("audit", "action", "refresh", "user", userFrom(r.Context()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

type revealReq struct {
	Project string `json:"project"`
	Secret  string `json:"secret"`
	Key     string `json:"key"`
}

func (s *Server) reveal(w http.ResponseWriter, r *http.Request) {
	// A custom header can't be sent cross-site without a CORS preflight,
	// which this server never approves, so this blocks CSRF.
	if r.Header.Get("X-Requested-With") != "smw" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req revealReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	v, ok := s.cache.value(r.Context(), req.Project, req.Secret, req.Key)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	// Audit the name of what was revealed, never the value.
	s.log.Info("audit", "action", "reveal", "user", userFrom(r.Context()),
		"project", req.Project, "secret", req.Secret, "key", req.Key)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"value": v})
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }

func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	if !s.cache.isReady() {
		http.Error(w, "loading", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ready"))
}

func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("Sec-Fetch-Site") == "" || r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	return strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://") == r.Host
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}
