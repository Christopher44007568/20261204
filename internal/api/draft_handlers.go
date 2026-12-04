package api

import "net/http"

type createDraftRequest struct {
	OwnerID string `json:"ownerId"`
	Label   string `json:"label"`
	Payload string `json:"payload"`
}

func (h *Handler) createDraft(w http.ResponseWriter, r *http.Request) {
	var body createDraftRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	draft := h.group.CreateDraft(body.OwnerID, body.Label, body.Payload)
	writeJSON(w, http.StatusCreated, draft)
}

func (h *Handler) listDrafts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.group.Drafts())
}

func (h *Handler) getDraft(w http.ResponseWriter, r *http.Request) {
	draft, err := h.group.GetDraft(r.PathValue("id"))
	if err != nil {
		writeError(w, groupStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

type continueDraftRequest struct {
	ActorID string `json:"actorId"`
	Payload string `json:"payload"`
}

func (h *Handler) continueDraft(w http.ResponseWriter, r *http.Request) {
	var body continueDraftRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	draft, err := h.group.ContinueDraft(r.PathValue("id"), body.ActorID, body.Payload)
	if err != nil {
		writeError(w, groupStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (h *Handler) view(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.group.View())
}
