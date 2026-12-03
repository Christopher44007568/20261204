package pub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

type reqLogKey struct{}

// reqLog is the per-request isolated output capture. Each request gets its own
// buffer, so concurrent requests never interleave log lines.
type reqLog struct {
	id    string
	lines []string
}

func (l *reqLog) logf(format string, args ...any) {
	if l == nil {
		return
	}
	l.lines = append(l.lines, time.Now().Format("15:04:05.000")+" "+fmt.Sprintf(format, args...))
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// ErrStaleRevision marks a request built on an outdated case revision. The
// handler discards the mutation and records a stale trace entry.
var ErrStaleRevision = apiError(http.StatusConflict, "STALE_REVISION", "请求基于过期版本，回调已丢弃并留痕")

// Server wires the store and routes.
type Server struct {
	store   *Store
	catalog *Catalog
	static  http.Handler
	mux     *http.ServeMux
}

// NewServer builds the API mux; static may be nil for handler-only tests.
func NewServer(store *Store, static http.Handler) *Server {
	s := &Server{store: store, catalog: store.Catalog(), static: static}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/catalog", s.handleCatalog)
	mux.HandleFunc("GET /api/sources", s.handleListSources)
	mux.HandleFunc("DELETE /api/sources/{id}", s.handleDeleteSource)
	mux.HandleFunc("GET /api/cases", s.handleListCases)
	mux.HandleFunc("POST /api/cases", s.handleCreateCase)
	mux.HandleFunc("GET /api/cases/{id}", s.handleGetCase)
	mux.HandleFunc("POST /api/cases/{id}/type", s.handleSetType)
	mux.HandleFunc("POST /api/cases/{id}/attachments", s.handleUpload)
	mux.HandleFunc("GET /api/cases/{id}/attachments/{slot}/download", s.handleDownload)
	mux.HandleFunc("POST /api/cases/{id}/declarations/{decl}/confirm", s.handleConfirmDecl)
	mux.HandleFunc("POST /api/cases/{id}/supplement", s.handleSupplement)
	mux.HandleFunc("POST /api/cases/{id}/request-list", s.handleGenerateRequestList)
	mux.HandleFunc("POST /api/cases/{id}/pending/{pid}/cleanup", s.handleCleanupPending)
	mux.HandleFunc("POST /api/cases/{id}/pending/{pid}/restore", s.handleRestorePending)
	mux.HandleFunc("POST /api/cases/{id}/submit", s.handleSubmit)
	mux.HandleFunc("GET /api/debug/requests", s.handleDebugRequests)
	mux.HandleFunc("GET /api/debug/requests/{id}", s.handleDebugRequest)
	if static != nil {
		mux.Handle("GET /", static)
	}
	s.mux = mux
	return s
}

// Handler returns the logging-wrapped root handler.
func (s *Server) Handler() http.Handler { return s.logging(s.mux) }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Handler().ServeHTTP(w, r)
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := r.Header.Get("X-Request-Id")
		if rid == "" {
			rid = newRequestID()
		}
		rl := &reqLog{id: rid, lines: []string{}}
		ctx := context.WithValue(r.Context(), reqLogKey{}, rl)
		r = r.WithContext(ctx)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		w.Header().Set("X-Request-Id", rid)
		start := time.Now()
		rl.logf("--> %s %s", r.Method, r.URL.RequestURI())
		next.ServeHTTP(sw, r)
		rl.logf("<-- %d in %dms", sw.status, time.Since(start).Milliseconds())
		rec := RequestRecord{
			ID: rid, Method: r.Method, Path: r.URL.Path, Status: sw.status,
			DurationMS: time.Since(start).Milliseconds(), Lines: append([]string{}, rl.lines...),
			At: Stamp(),
		}
		s.store.AddRequestRecord(rec)
		log.Printf("[%s] %s %s -> %d (%dms)", rid, r.Method, r.URL.Path, sw.status, rec.DurationMS)
	})
}

func requestLog(r *http.Request) *reqLog {
	rl, _ := r.Context().Value(reqLogKey{}).(*reqLog)
	return rl
}

func requestID(r *http.Request) string {
	if rid := r.Header.Get("X-Request-Id"); rid != "" {
		return rid
	}
	if rl := requestLog(r); rl != nil {
		return rl.id
	}
	return ""
}

func newRequestID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "req-" + time.Now().Format("20060102T150405.000") + "-" + hex.EncodeToString(b)
}

func newCaseID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return fmt.Sprintf("PUB-2026-%s", strings.ToUpper(hex.EncodeToString(b)))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeAPIError(w http.ResponseWriter, err error) {
	var ae *APIError
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, map[string]any{"error": ae})
		return
	}
	if errors.Is(err, ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": &APIError{Status: 404, Code: "NOT_FOUND", Message: "资源不存在"},
		})
		return
	}
	log.Printf("handler error: %v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"error": &APIError{Status: 500, Code: "INTERNAL", Message: err.Error()},
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	if err := dec.Decode(dst); err != nil {
		return apiError(400, "BAD_JSON", "请求体不是合法 JSON: %v", err)
	}
	return nil
}

type baseRequest struct {
	RequestID string `json:"request_id"`
	BaseRev   int64  `json:"base_rev"`
	By        string `json:"by"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"ok": true, "service": "pubintake", "time": Stamp(),
		"request_id": requestID(r),
	})
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.catalog)
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"sources": s.store.ListSources()})
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	src, linked, err := s.store.DeleteSource(id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	requestLog(r).logf("source %s deleted; linked cases %v", id, linked)
	writeJSON(w, 200, map[string]any{"ok": true, "source": src, "linked_cases": linked})
}

func (s *Server) handleListCases(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"cases": s.store.ListCases()})
}

func (s *Server) handleGetCase(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	view, err := s.store.GetCase(id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, 200, view)
}

func (s *Server) handleDebugRequests(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if q := r.URL.Query().Get("limit"); q != "" {
		if n, err := fmt.Sscanf(q, "%d", &limit); n != 1 || err != nil {
			limit = 50
		}
	}
	writeJSON(w, 200, map[string]any{"requests": s.store.RequestRecords(limit)})
}

func (s *Server) handleDebugRequest(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.store.RequestRecord(r.PathValue("id"))
	if !ok {
		writeAPIError(w, ErrNotFound)
		return
	}
	writeJSON(w, 200, rec)
}
