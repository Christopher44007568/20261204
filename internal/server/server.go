// Package server wires the read-only protocol data API and the embedded
// static bench UI. It contains no protocol decision logic: isolation,
// identity correlation, timeout, duplicate and permission checks are all
// performed by the frontend guard.
package server

import (
	"encoding/json"
	"log"
	"mime"
	"net/http"

	"ipbbench/assets"
	"ipbbench/internal/protocol"
)

// Server is the HTTP handler for the bench.
type Server struct {
	mux *http.ServeMux
}

// New builds the server with API routes and the embedded web UI.
func New() *Server {
	s := &Server{mux: http.NewServeMux()}
	// Ensure ES modules are served with a JavaScript MIME type so browsers
	// accept <script type="module" src="*.mjs"> under strict MIME checks.
	_ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".css", "text/css; charset=utf-8")
	s.mux.HandleFunc("GET /api/protocol/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/protocol/samples", s.handleSamples)
	s.mux.HandleFunc("GET /api/protocol/timeout-records", s.handleTimeoutRecords)
	// The sandboxed plugin iframe runs with an opaque origin
	// (sandbox="allow-scripts" without allow-same-origin). Its ES module
	// scripts are CORS-checked, so expose the embedded assets with a
	// permissive local-only CORS header. All traffic remains on 127.0.0.1.
	fileHandler := http.FileServerFS(assets.WebFS())
	s.mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		fileHandler.ServeHTTP(w, r)
	}))
	return s
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler { return s.mux }

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("encode json: %v", err)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, protocol.Info())
}

func (s *Server) handleSamples(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"samples": protocol.Samples(),
		"count":   len(protocol.Samples()),
	})
}

func (s *Server) handleTimeoutRecords(w http.ResponseWriter, _ *http.Request) {
	records := protocol.TimeoutRecords()
	writeJSON(w, http.StatusOK, map[string]any{
		"records": records,
		"count":   len(records),
	})
}
