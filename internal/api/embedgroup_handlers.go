package api

import (
	"errors"
	"net/http"

	"embedmediator/internal/embedgroup"
)

func groupStatus(err error) int {
	switch {
	case errors.Is(err, embedgroup.ErrRunNotFound),
		errors.Is(err, embedgroup.ErrDraftNotFound):
		return http.StatusNotFound
	case errors.Is(err, embedgroup.ErrNotDraftOwner):
		return http.StatusForbidden
	default:
		return http.StatusConflict
	}
}

type startRunRequest struct {
	State map[string]any `json:"state"`
}

func (h *Handler) startRun(w http.ResponseWriter, r *http.Request) {
	body := startRunRequest{}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, h.group.StartRun(body.State))
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := h.group.GetRun(r.PathValue("id"))
	if err != nil {
		writeError(w, groupStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) updateState(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	run, err := h.group.UpdateState(r.PathValue("id"), body)
	if err != nil {
		writeError(w, groupStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) finishRun(w http.ResponseWriter, r *http.Request) {
	run, err := h.group.FinishRun(r.PathValue("id"))
	if err != nil {
		writeError(w, groupStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

type candidateRequest struct {
	RequestID  string `json:"requestId"`
	Capability string `json:"capability"`
	Code       string `json:"code"`
	Message    string `json:"message"`
}

func (h *Handler) addCandidate(w http.ResponseWriter, r *http.Request) {
	var body candidateRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	candidate, err := h.group.AddErrorCandidate(
		r.PathValue("id"), body.RequestID, body.Capability, body.Code, body.Message,
	)
	if err != nil {
		writeError(w, groupStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, candidate)
}

func (h *Handler) listCandidates(w http.ResponseWriter, r *http.Request) {
	candidates, err := h.group.Candidates(r.PathValue("id"))
	if err != nil {
		writeError(w, groupStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, candidates)
}
