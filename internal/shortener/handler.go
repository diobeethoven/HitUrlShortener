// Package shortener implements the Klyro HTTP API and URL shortening logic.
package shortener

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"klyro/internal/metrics"
	"klyro/internal/store"
)

// Store is what the HTTP layer needs from a storage backend.
type Store interface {
	Create(ctx context.Context, l store.Link) error
	Get(ctx context.Context, code string) (store.Link, error)
	IncrementClicks(ctx context.Context, code string) error
	List(ctx context.Context, limit int) ([]store.Link, error)
	Delete(ctx context.Context, code string) error
	Ping(ctx context.Context) error
}

type Server struct {
	store   Store
	baseURL string // e.g. "http://localhost:8080"; empty = use the request Host
	logger  *slog.Logger
	now     func() time.Time

	// Token protects the management API when non-empty.
	Token   string
	Metrics *metrics.Registry
}

func New(st Store, baseURL string, logger *slog.Logger) *Server {
	return &Server{
		store:   st,
		baseURL: strings.TrimRight(baseURL, "/"),
		logger:  logger,
		now:     time.Now,
		Metrics: metrics.New(),
	}
}

// Routes registers all endpoints. webFS holds the UI files (index.html etc).
func (s *Server) Routes(webFS fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("POST /api/links", s.requireToken(s.handleCreate))
	mux.HandleFunc("GET /api/links", s.requireToken(s.handleList))
	mux.HandleFunc("GET /api/links/{code}", s.requireToken(s.handleGet))
	mux.HandleFunc("DELETE /api/links/{code}", s.requireToken(s.handleDelete))
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(webFS)))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, webFS, "index.html")
	})
	mux.HandleFunc("GET /{code}", s.handleRedirect)
	return s.logRequests(mux)
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		s.logger.Warn("not ready", "err", err)
		writeError(w, http.StatusServiceUnavailable, "storage unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) requireToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Token != "" {
			got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			// Compare digests so the check takes the same time for any length.
			a, b := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(s.Token))
			if !ok || subtle.ConstantTimeCompare(a[:], b[:]) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeError(w, http.StatusUnauthorized, "missing or invalid API token")
				return
			}
		}
		next(w, r)
	}
}

type createRequest struct {
	URL          string `json:"url"`
	Alias        string `json:"alias"`
	ExpiresInHrs int    `json:"expires_in_hours"`
}

type linkResponse struct {
	store.Link
	ShortURL string `json:"short_url"`
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	target, err := normalizeURL(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ExpiresInHrs < 0 || req.ExpiresInHrs > 24*365*10 {
		writeError(w, http.StatusBadRequest, "expires_in_hours must be between 0 and 87600")
		return
	}

	now := s.now().UTC().Truncate(time.Second)
	link := store.Link{URL: target, CreatedAt: now}
	if req.ExpiresInHrs > 0 {
		exp := now.Add(time.Duration(req.ExpiresInHrs) * time.Hour)
		link.ExpiresAt = &exp
	}

	if req.Alias != "" {
		if err := validateAlias(req.Alias); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		link.Code = req.Alias
		err = s.store.Create(r.Context(), link)
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, "alias is already taken")
			return
		}
	} else {
		// Random 7-char code (62^7 ≈ 3.5 trillion combinations); retry on the rare collision.
		for attempt := 0; attempt < 5; attempt++ {
			if link.Code, err = randomCode(7); err != nil {
				break
			}
			if err = s.store.Create(r.Context(), link); !errors.Is(err, store.ErrConflict) {
				break
			}
		}
	}
	if err != nil {
		s.internalError(w, "create link", err)
		return
	}
	writeJSON(w, http.StatusCreated, s.toResponse(r, link))
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	links, err := s.store.List(r.Context(), 100)
	if err != nil {
		s.internalError(w, "list links", err)
		return
	}
	out := make([]linkResponse, 0, len(links))
	for _, l := range links {
		out = append(out, s.toResponse(r, l))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	l, err := s.store.Get(r.Context(), r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		s.internalError(w, "get link", err)
		return
	}
	writeJSON(w, http.StatusOK, s.toResponse(r, l))
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	err := s.store.Delete(r.Context(), r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		s.internalError(w, "delete link", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRedirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	l, err := s.store.Get(r.Context(), code)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "404 - link not found", http.StatusNotFound)
		return
	}
	if err != nil {
		s.internalError(w, "redirect", err)
		return
	}
	if l.Expired(s.now()) {
		http.Error(w, "410 - link has expired", http.StatusGone)
		return
	}
	if err := s.store.IncrementClicks(r.Context(), code); err != nil {
		s.logger.Warn("failed to increment clicks", "code", code, "err", err)
	}
	// 302 (not 301) so browsers don't cache the redirect and every click is counted.
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, l.URL, http.StatusFound)
}

func (s *Server) toResponse(r *http.Request, l store.Link) linkResponse {
	base := s.baseURL
	if base == "" {
		scheme := "http"
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	return linkResponse{Link: l, ShortURL: base + "/" + l.Code}
}

func (s *Server) internalError(w http.ResponseWriter, op string, err error) {
	s.logger.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		route := r.Pattern // set by ServeMux; empty when nothing matched
		if route == "" {
			route = "unmatched"
		}
		s.Metrics.Observe(route, rec.status, time.Since(start))
		s.logger.Info("request", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "dur", time.Since(start).Round(time.Microsecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
