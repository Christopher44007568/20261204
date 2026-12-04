package api

import (
	"net/http"

	"embedmediator/internal/mediator"
)

type submitRequest struct {
	TokenID    string `json:"tokenId"`
	Capability string `json:"capability"`
	Reason     string `json:"reason"`
}

func (h *Handler) submitRequest(w http.ResponseWriter, r *http.Request) {
	var body submitRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := h.broker.SubmitRequest(body.TokenID, mediator.Capability(body.Capability), body.Reason)
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (h *Handler) listRequests(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.broker.History())
}

func (h *Handler) getRequest(w http.ResponseWriter, r *http.Request) {
	req, err := h.broker.FindRequest(r.PathValue("id"))
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (h *Handler) grantRequest(w http.ResponseWriter, r *http.Request) {
	req, err := h.broker.Grant(r.PathValue("id"))
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

type denyRequest struct {
	Reason string `json:"reason"`
}

func (h *Handler) denyRequest(w http.ResponseWriter, r *http.Request) {
	var body denyRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := h.broker.Deny(r.PathValue("id"), body.Reason)
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

type expireRequest struct {
	TokenID string `json:"tokenId"`
}

func (h *Handler) expireRequests(w http.ResponseWriter, r *http.Request) {
	var body expireRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	count := h.broker.MarkTokenExpired(body.TokenID)
	writeJSON(w, http.StatusOK, map[string]int{"expired": count})
}

func (h *Handler) activeGrants(w http.ResponseWriter, r *http.Request) {
	instanceID := r.URL.Query().Get("instanceId")
	writeJSON(w, http.StatusOK, map[string]any{
		"instanceId":   instanceID,
		"capabilities": h.broker.ActiveGrants(instanceID),
	})
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.broker.History())
}
