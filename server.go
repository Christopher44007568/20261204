package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Server exposes the isolation queue to the 内容隔环节界面 (isolation UI).
type Server struct {
	store *Store
	queue *Queue
	mux   *http.ServeMux
}

func NewServer(store *Store, queue *Queue) *Server {
	s := &Server{store: store, queue: queue, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /tasks", s.handleSubmit)
	s.mux.HandleFunc("GET /tasks", s.handleList)
	s.mux.HandleFunc("GET /tasks/{id}", s.handleGet)
	s.mux.HandleFunc("POST /tasks/{id}/preview", s.handlePreview)
	s.mux.HandleFunc("POST /tasks/{id}/approve", s.handleApprove)
	s.mux.HandleFunc("POST /tasks/{id}/reject", s.handleReject)
	s.mux.HandleFunc("POST /tasks/{id}/retry", s.handleRetry)
	s.mux.HandleFunc("POST /tasks/{id}/continue", s.handleContinue)
	s.mux.HandleFunc("GET /tasks/{id}/open", s.handleOpen)
	s.mux.HandleFunc("POST /queue/close", s.handleCloseQueue)
	s.mux.HandleFunc("GET /queue", s.handleQueueStatus)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func sessionOf(r *http.Request) string {
	if v := r.Header.Get("X-Session"); v != "" {
		return v
	}
	return "anonymous"
}

type submitRequest struct {
	Owner   string `json:"owner"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	var req submitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	t, err := s.submit(req.Owner, ContentType(req.Type), req.Content, "")
	if err != nil {
		if errors.Is(err, ErrQueueClosed) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	snap, _ := s.store.Snapshot(t.ID)
	writeJSON(w, http.StatusCreated, snap)
}

func (s *Server) submit(owner string, ctype ContentType, raw, replaces string) (*Task, error) {
	switch ctype {
	case ContentHTML, ContentSVG, ContentMarkdown:
	default:
		return nil, errors.New("type must be one of: html, svg, markdown")
	}
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("content must not be empty")
	}
	if owner == "" {
		owner = "anonymous"
	}
	t, err := s.store.Add(owner, ctype, raw, replaces)
	if err != nil {
		return nil, err
	}
	s.queue.Submit(t.ID)
	return t, nil
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.List())
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	t, ok := s.store.Snapshot(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// handlePreview returns the sanitized preview for human review and caches
// it in the caller's session cache. Rejected content is already purged.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	t, ok := s.store.Snapshot(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if t.Decision == DecisionRejected {
		writeErr(w, http.StatusGone, ErrGone.Error())
		return
	}
	if t.Sanitize != SanitizeDone {
		writeErr(w, http.StatusConflict, "content is not sanitized yet")
		return
	}
	session := sessionOf(r)
	s.store.CachePreview(session, t.ID, t.Preview)
	writeJSON(w, http.StatusOK, map[string]string{
		"task_id": t.ID,
		"preview": t.Preview,
	})
}

type decideRequest struct {
	By string `json:"by"`
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request, approve bool) {
	var req decideRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.By == "" {
		req.By = "reviewer"
	}
	t, err := s.store.Decide(r.PathValue("id"), req.By, approve)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	s.decide(w, r, true)
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	s.decide(w, r, false)
}

// handleRetry creates a brand-new isolation task for the same content.
// The old task keeps its own state; nothing is reopened in place.
func (s *Server) handleRetry(w http.ResponseWriter, r *http.Request) {
	old, ok := s.store.Snapshot(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if old.Decision == DecisionRejected || old.Raw == "" {
		writeErr(w, http.StatusGone, ErrGone.Error())
		return
	}
	t, err := s.submit(old.Owner, old.Type, old.Raw, old.ID)
	if err != nil {
		if errors.Is(err, ErrQueueClosed) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	snap, _ := s.store.Snapshot(t.ID)
	writeJSON(w, http.StatusCreated, snap)
}

// handleContinue models the user continuing to operate inside the
// isolation stage. Whether the operation succeeds or fails, this
// session's preview cache is always cleared afterwards.
func (s *Server) handleContinue(w http.ResponseWriter, r *http.Request) {
	session := sessionOf(r)
	defer s.store.ClearSession(session)

	t, ok := s.store.Snapshot(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if t.Decision == DecisionRejected {
		writeErr(w, http.StatusGone, ErrGone.Error())
		return
	}
	if t.Sanitize != SanitizeDone {
		writeErr(w, http.StatusConflict, "task is not ready to continue")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"task_id": t.ID,
		"status":  "continued; session cache cleared",
	})
}

// handleOpen is the release entry point. Only human-approved content can
// be opened; rejected content is purged and always answers 410 Gone.
func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	t, ok := s.store.Snapshot(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if t.Decision == DecisionRejected {
		writeErr(w, http.StatusGone, ErrGone.Error())
		return
	}
	if t.Decision != DecisionApproved {
		writeErr(w, http.StatusForbidden, "content awaits human approval")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(t.Preview))
}

// handleCloseQueue closes the queue. Unfinished tasks stay owned by
// their submitters and are reported as retained, never dropped silently.
func (s *Server) handleCloseQueue(w http.ResponseWriter, r *http.Request) {
	retained := s.store.Close()
	writeJSON(w, http.StatusOK, map[string]any{
		"closed":   true,
		"retained": retained,
	})
}

func (s *Server) handleQueueStatus(w http.ResponseWriter, r *http.Request) {
	tasks := s.store.List()
	counts := map[string]int{}
	for _, t := range tasks {
		counts[string(t.Sanitize)+"/"+string(t.Decision)]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"closed": s.store.Closed(),
		"total":  len(tasks),
		"states": counts,
	})
}
