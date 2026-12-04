package api

import (
	"errors"
	"net/http"

	"embedmediator/internal/mediator"
)

func mediatorStatus(err error) int {
	switch {
	case errors.Is(err, mediator.ErrSandboxNotFound),
		errors.Is(err, mediator.ErrTokenNotFound),
		errors.Is(err, mediator.ErrRequestNotFound):
		return http.StatusNotFound
	case errors.Is(err, mediator.ErrTokenExpired),
		errors.Is(err, mediator.ErrTokenRevoked),
		errors.Is(err, mediator.ErrCapabilityMissing):
		return http.StatusForbidden
	default:
		return http.StatusConflict
	}
}

func (h *Handler) openSandbox(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusCreated, h.broker.OpenSandbox())
}

func (h *Handler) getSandbox(w http.ResponseWriter, r *http.Request) {
	sandbox, err := h.broker.GetSandbox(r.PathValue("id"))
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, sandbox)
}

func (h *Handler) closeSandbox(w http.ResponseWriter, r *http.Request) {
	if err := h.broker.CloseSandbox(r.PathValue("id")); err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	sandbox, _ := h.broker.GetSandbox(r.PathValue("id"))
	writeJSON(w, http.StatusOK, sandbox)
}

func (h *Handler) rebuildSandbox(w http.ResponseWriter, r *http.Request) {
	sandbox, err := h.broker.RebuildInstance(r.PathValue("id"))
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, sandbox)
}

type issueTokenRequest struct {
	SandboxID    string   `json:"sandboxId"`
	Capabilities []string `json:"capabilities"`
}

func (h *Handler) issueToken(w http.ResponseWriter, r *http.Request) {
	var body issueTokenRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	caps := make([]mediator.Capability, len(body.Capabilities))
	for index, value := range body.Capabilities {
		caps[index] = mediator.Capability(value)
	}
	token, err := h.broker.IssueToken(body.SandboxID, caps)
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, token)
}

func (h *Handler) getToken(w http.ResponseWriter, r *http.Request) {
	token, err := h.broker.GetToken(r.PathValue("id"))
	if err != nil {
		writeError(w, mediatorStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, token)
}
