package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// Agreed response fields shared with the frontend client.
type parseRequest struct {
	CSS string `json:"css"`
}

type parseResponse struct {
	RequestID string             `json:"requestId"`
	Variables []ImportVariable   `json:"variables"`
	Rejected  []rejectedVariable `json:"rejected"`
	Warnings  []string           `json:"warnings"`
	ExpiresAt time.Time          `json:"expiresAt"`
}

type rejectedVariable struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

type commitRequest struct {
	RequestID string `json:"requestId"`
}

type commitResponse struct {
	Applied      []ImportVariable `json:"applied"`
	ThemeVersion int64            `json:"themeVersion"`
	CommittedAt  time.Time        `json:"committedAt"`
}

type cancelRequest struct {
	RequestID string `json:"requestId"`
}

type statusResponse struct {
	RequestID string `json:"requestId"`
	Status    string `json:"status"`
}

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, apiError{Error: msg})
}

// Server wires the import store to HTTP handlers.
type Server struct {
	store        *ImportStore
	themeVersion int64
}

func NewServer(store *ImportStore) *Server {
	return &Server{store: store}
}

// handleParse accepts a CSS snippet, sanitizes it server-side as a
// second line of defense, and opens a cancellable import request.
func (s *Server) handleParse(w http.ResponseWriter, r *http.Request) {
	var req parseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.CSS) > 256*1024 {
		writeErr(w, http.StatusRequestEntityTooLarge, "css snippet too large")
		return
	}
	vars, rejected, warnings := SanitizeCSS(req.CSS)
	impReq, _, err := s.store.Begin(r.Context(), vars)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "cannot start import")
		return
	}
	writeJSON(w, http.StatusOK, parseResponse{
		RequestID: impReq.ID,
		Variables: vars,
		Rejected:  rejected,
		Warnings:  warnings,
		ExpiresAt: impReq.CreatedAt.Add(s.store.ttl),
	})
}

// handleCommit applies a pending import. If the request was cancelled
// or expired, the commit fails and the client keeps its original theme.
func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request) {
	var req commitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	impReq, err := s.store.Commit(req.RequestID)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "import request not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.themeVersion++
	writeJSON(w, http.StatusOK, commitResponse{
		Applied:      impReq.Variables,
		ThemeVersion: s.themeVersion,
		CommittedAt:  time.Now(),
	})
}

// handleCancel cancels one import request independently.
func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req cancelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := s.store.Cancel(req.RequestID); errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "import request not found")
		return
	}
	writeJSON(w, http.StatusOK, statusResponse{RequestID: req.RequestID, Status: "cancelled"})
}

// handleStatus reports the status of one import request.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("requestId")
	if id == "" {
		writeErr(w, http.StatusBadRequest, "requestId is required")
		return
	}
	status, err := s.store.Status(id)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "import request not found")
		return
	}
	writeJSON(w, http.StatusOK, statusResponse{RequestID: id, Status: status})
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/theme-import/parse", s.handleParse)
	mux.HandleFunc("POST /api/theme-import/commit", s.handleCommit)
	mux.HandleFunc("POST /api/theme-import/cancel", s.handleCancel)
	mux.HandleFunc("GET /api/theme-import/status", s.handleStatus)
	return mux
}
