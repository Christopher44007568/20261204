package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"countersign/internal/domain"
	"countersign/internal/store"
)

func (s *Server) routes() {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/health", s.handleHealth)
	api.HandleFunc("GET /api/mode", s.handleGetMode)
	api.HandleFunc("PUT /api/mode", s.handleSetMode)
	api.HandleFunc("GET /api/reviewers", s.handleReviewers)
	api.HandleFunc("GET /api/items", s.handleListItems)
	api.HandleFunc("POST /api/items", s.handleCreateItem)
	api.HandleFunc("GET /api/items/{id}", s.handleGetItem)
	api.HandleFunc("PUT /api/items/{id}/closed", s.handleSetClosed)
	api.HandleFunc("PUT /api/items/{id}/opinions/{reviewer}", s.handleUpsertOpinion)
	api.HandleFunc("POST /api/items/{id}/opinions/{reviewer}/withdraw", s.handleWithdraw)
	api.HandleFunc("POST /api/items/{id}/supplements", s.handleSupplement)
	api.HandleFunc("GET /api/items/{id}/history", s.handleHistory)
	api.HandleFunc("GET /api/summary", s.handleSummary)

	// 幂等去重 -> 模式切换，顺序保证离线/超时下不产生重复副作用。
	chain := s.modeMiddleware(s.idempotencyMiddleware(api))
	s.mux.Handle("/api/", chain)
	s.mux.Handle("/", StaticHandler())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGetMode(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"mode": string(s.store.Mode())})
}

func (s *Server) handleSetMode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	mode := store.Mode(req.Mode)
	switch mode {
	case store.ModeSuccess, store.ModeOffline, store.ModeTimeout:
	default:
		writeError(w, http.StatusBadRequest, "bad_mode", "mode 必须是 success/offline/timeout")
		return
	}
	s.store.SetMode(mode)
	writeJSON(w, http.StatusOK, map[string]string{"mode": string(mode)})
}

func (s *Server) handleReviewers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"reviewers": s.store.Reviewers()})
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	items := s.store.ListItems()
	writeJSON(w, http.StatusOK, domain.ComputeAll(items))
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	items := s.store.ListItems()
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     items,
		"summary":   domain.ComputeAll(items),
		"reviewers": s.store.Reviewers(),
	})
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	it, err := s.store.GetItem(r.PathValue("id"))
	if err != nil {
		writeNotFound(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"item":    it,
		"summary": domain.ComputeItem(it),
	})
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Title = strings.TrimSpace(req.Title)
	if req.ID == "" || req.Title == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "id 和 title 不能为空")
		return
	}
	if _, err := s.store.GetItem(req.ID); err == nil {
		writeError(w, http.StatusConflict, "exists", "审查项 ID 已存在")
		return
	}
	it := s.store.CreateItem(req.ID, req.Title, req.Content)
	writeJSON(w, http.StatusCreated, map[string]any{
		"item":    it,
		"summary": domain.ComputeItem(it),
	})
}

func (s *Server) handleSetClosed(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Closed bool   `json:"closed"`
		Actor  string `json:"actor"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	it, err := s.store.SetClosed(r.PathValue("id"), req.Closed, req.Actor)
	if err != nil {
		writeNotFound(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"item":    it,
		"summary": domain.ComputeItem(it),
	})
}

func writeNotFound(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", err.Error())
}
