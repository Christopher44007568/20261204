package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"countersign/internal/domain"
	"countersign/internal/store"
)

func (s *Server) handleUpsertOpinion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	it, err := s.store.UpsertOpinion(
		r.PathValue("id"),
		r.PathValue("reviewer"),
		domain.Decision(req.Decision),
		req.Comment,
	)
	if err != nil {
		writeOpinionError(w, err)
		return
	}
	// 意见更新后立即基于最新数据重算汇总并随响应返回。
	writeJSON(w, http.StatusOK, map[string]any{
		"item":    it,
		"summary": domain.ComputeItem(it),
	})
}

func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	// 撤回允许空 body。
	_ = json.NewDecoder(r.Body).Decode(&req)

	it, err := s.store.WithdrawOpinion(
		r.PathValue("id"),
		r.PathValue("reviewer"),
		req.Reason,
	)
	if err != nil {
		writeOpinionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"item":    it,
		"summary": domain.ComputeItem(it),
	})
}

func (s *Server) handleSupplement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NoteID  string `json:"noteId"`
		Author  string `json:"author"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.NoteID == "" || req.Content == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "noteId 和 content 不能为空")
		return
	}
	it, err := s.store.AddSupplement(r.PathValue("id"), req.NoteID, req.Author, req.Content)
	if err != nil {
		writeOpinionError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"item":    it,
		"summary": domain.ComputeItem(it),
	})
}

// handleHistory 返回审查项的完整只读历史：意见版本 + 条目事件，
// 历史仅作查看，不提供任何修改入口。
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	it, err := s.store.GetItem(r.PathValue("id"))
	if err != nil {
		writeOpinionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"itemId":   it.ID,
		"events":   it.Events,
		"opinions": it.Opinions,
	})
}

func writeOpinionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, store.ErrItemClosed):
		writeError(w, http.StatusConflict, "item_closed", err.Error())
	case errors.Is(err, store.ErrBadReviewer):
		writeError(w, http.StatusBadRequest, "bad_reviewer", err.Error())
	case errors.Is(err, store.ErrBadDecision):
		writeError(w, http.StatusBadRequest, "bad_decision", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}
