package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"publication-correction/internal/correction"
)

type Handler struct {
	svc *correction.Service
}

func NewHandler(svc *correction.Service) *Handler { return &Handler{svc: svc} }

// entryPoint names the dual write entries so concurrent operations stay
// distinguishable in the operation log.
func entryPoint(r *http.Request) string {
	entry := r.Header.Get("X-Entry-Point")
	if strings.TrimSpace(entry) == "" {
		entry = "default"
	}
	return entry
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/reference", h.reference)
	mux.HandleFunc("GET /api/boundary-data", h.boundaryData)
	mux.HandleFunc("GET /api/corrections", h.listCorrections)
	mux.HandleFunc("POST /api/corrections", h.createCorrection)
	mux.HandleFunc("PUT /api/corrections/{id}", h.updateCorrection)
	mux.HandleFunc("POST /api/corrections/{id}/withdraw", h.withdraw)
	mux.HandleFunc("POST /api/corrections/{id}/follow-up", h.followUp)
	mux.HandleFunc("GET /api/conflicts", h.listConflicts)
	mux.HandleFunc("POST /api/conflicts/merge", h.merge)
	mux.HandleFunc("GET /api/releases", h.listReleases)
	mux.HandleFunc("POST /api/releases/generate", h.generate)
	mux.HandleFunc("GET /api/drafts", h.listDrafts)
	mux.HandleFunc("PUT /api/drafts", h.saveDraft)
	mux.HandleFunc("GET /api/checkpoints", h.listCheckpoints)
	mux.HandleFunc("POST /api/checkpoints", h.createCheckpoint)
	mux.HandleFunc("POST /api/checkpoints/{id}/rollback", h.rollback)
	mux.HandleFunc("GET /api/operations", h.operations)
}

func (h *Handler) reference(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.ListReferenceData()
	writeResult(w, data, err)
}

func (h *Handler) listCorrections(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.ListCorrections()
	writeResult(w, data, err)
}

func (h *Handler) createCorrection(w http.ResponseWriter, r *http.Request) {
	var in correction.CorrectionInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, err)
		return
	}
	data, err := h.svc.CreateCorrection(in, entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) updateCorrection(w http.ResponseWriter, r *http.Request) {
	var in correction.CorrectionInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, err)
		return
	}
	data, err := h.svc.UpdateCorrection(r.PathValue("id"), in, entryPoint(r))
	writeResult(w, data, err)
}

type withdrawRequest struct {
	Reason string `json:"reason"`
}

func (h *Handler) withdraw(w http.ResponseWriter, r *http.Request) {
	var in withdrawRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, err)
		return
	}
	data, err := h.svc.WithdrawCorrection(r.PathValue("id"), in.Reason, entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) followUp(w http.ResponseWriter, r *http.Request) {
	var in correction.CorrectionInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, err)
		return
	}
	data, err := h.svc.NewCorrectionOnPublished(r.PathValue("id"), in, entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) listConflicts(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.ListConflicts()
	writeResult(w, data, err)
}

func (h *Handler) merge(w http.ResponseWriter, r *http.Request) {
	var in correction.MergeInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, err)
		return
	}
	data, err := h.svc.MergeConflict(in, entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) listReleases(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.ListReleases()
	writeResult(w, data, err)
}

func (h *Handler) generate(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.GenerateRelease(entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) listDrafts(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.ListDrafts()
	writeResult(w, data, err)
}

func (h *Handler) saveDraft(w http.ResponseWriter, r *http.Request) {
	var in correction.DraftInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, err)
		return
	}
	data, err := h.svc.SaveDraft(in, entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) listCheckpoints(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.ListCheckpoints()
	writeResult(w, data, err)
}

type checkpointRequest struct {
	Label string `json:"label"`
}

func (h *Handler) createCheckpoint(w http.ResponseWriter, r *http.Request) {
	var in checkpointRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, err)
		return
	}
	data, err := h.svc.CreateCheckpoint(in.Label, entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) rollback(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.RollbackCheckpoint(r.PathValue("id"), entryPoint(r))
	writeResult(w, data, err)
}

func (h *Handler) operations(w http.ResponseWriter, r *http.Request) {
	data, err := h.svc.OperationLog()
	writeResult(w, data, err)
}

func decodeBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &correction.ServiceError{Status: 400, Message: "请求体不是合法 JSON 或包含未知字段: " + err.Error()}
	}
	return nil
}

func writeResult(w http.ResponseWriter, data any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": data})
}

func writeError(w http.ResponseWriter, err error) {
	var se *correction.ServiceError
	if errors.As(err, &se) {
		writeJSON(w, se.Status, map[string]any{"ok": false, "error": se.Message})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
