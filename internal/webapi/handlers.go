package webapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"fundscreen/internal/recproxy"
	"fundscreen/internal/screening"
)

// Handler bundles the service and recording proxy dependencies.
type Handler struct {
	Service *screening.Service
	Proxy   *recproxy.Proxy
}

// New constructs the HTTP handler set.
func New(svc *screening.Service, proxy *recproxy.Proxy) *Handler {
	return &Handler{Service: svc, Proxy: proxy}
}

// Routes registers every endpoint on the given mux.
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("POST /api/applications", h.createApplication)
	mux.HandleFunc("GET /api/applications", h.listApplications)
	mux.HandleFunc("GET /api/applications/{id}", h.getApplication)
	mux.HandleFunc("PATCH /api/applications/{id}/fields", h.patchFields)
	mux.HandleFunc("POST /api/applications/{id}/materials", h.uploadMaterial)
	mux.HandleFunc("GET /api/applications/{id}/materials/{materialID}", h.downloadMaterial)
	mux.HandleFunc("POST /api/applications/{id}/exceptions", h.grantException)
	mux.HandleFunc("GET /api/applications/{id}/exceptions", h.listExceptions)
	mux.HandleFunc("POST /api/applications/{id}/exceptions/{excID}/revoke", h.revokeException)
	mux.HandleFunc("POST /api/applications/{id}/exceptions/{excID}/reapprove", h.reapproveException)
	mux.HandleFunc("POST /api/applications/{id}/screenings", h.runScreening)
	mux.HandleFunc("GET /api/applications/{id}/screenings", h.listScreenings)
	mux.HandleFunc("POST /api/screenings/{runID}/confirm", h.confirmScreening)
	mux.HandleFunc("GET /api/screenings/{runID}", h.getScreening)
	mux.HandleFunc("PUT /api/rules", h.updateRules)
	mux.HandleFunc("GET /api/rules", h.getRules)
	mux.HandleFunc("GET /api/proxy/records", h.listProxyRecords)
	mux.HandleFunc("POST /api/proxy/records/{recordID}/replay", h.replayRecord)
	mux.HandleFunc("GET /api/proxy/replays", h.listReplays)
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type createAppRequest struct {
	ID     string                      `json:"id"`
	Fields screening.ApplicationFields `json:"fields"`
}

func (h *Handler) createApplication(w http.ResponseWriter, r *http.Request) {
	var req createAppRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, errors.New("id is required"))
		return
	}
	app := h.Service.CreateApplication(req.ID, req.Fields)
	writeJSON(w, http.StatusCreated, app)
}

func (h *Handler) listApplications(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.Service.Store().ListApplications())
}

func (h *Handler) getApplication(w http.ResponseWriter, r *http.Request) {
	app, err := h.Service.Store().GetApplication(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (h *Handler) patchFields(w http.ResponseWriter, r *http.Request) {
	var patch screening.FieldPatch
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	app, ev, err := h.Service.PatchFields(r.PathValue("id"), patch)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"application": app, "evaluation": ev})
}

func (h *Handler) uploadMaterial(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mtype := r.FormValue("type")
	if mtype == "" {
		writeError(w, http.StatusBadRequest, errors.New("form field type is required"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	defer file.Close()
	blob, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	sum := sha256.Sum256(blob)
	mat := screening.NewMaterial(
		"mat-"+hex.EncodeToString(sum[:12]),
		mtype, header.Filename, header.Size,
		hex.EncodeToString(sum[:]), time.Now().UTC(),
	)
	app, ev, err := h.Service.UploadMaterial(r.PathValue("id"), mat, blob)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"material": mat, "application": app, "evaluation": ev})
}

func (h *Handler) downloadMaterial(w http.ResponseWriter, r *http.Request) {
	blob, err := h.Service.Store().MaterialBlob(r.PathValue("materialID"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(blob)
}

func (h *Handler) grantException(w http.ResponseWriter, r *http.Request) {
	var exc screening.ManualException
	if err := decodeJSON(r, &exc); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if exc.ID == "" {
		writeError(w, http.StatusBadRequest, errors.New("exception id is required"))
		return
	}
	saved, err := h.Service.GrantException(r.PathValue("id"), exc)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (h *Handler) listExceptions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.Service.Store().ListExceptions(r.PathValue("id")))
}

func (h *Handler) revokeException(w http.ResponseWriter, r *http.Request) {
	if err := h.Service.RevokeException(r.PathValue("id"), r.PathValue("excID")); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

type reapproveRequest struct {
	Approver  string    `json:"approver"`
	Note      string    `json:"note"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (h *Handler) reapproveException(w http.ResponseWriter, r *http.Request) {
	var req reapproveRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	exc, err := h.Service.ReapproveException(r.PathValue("id"), r.PathValue("excID"),
		req.Approver, req.Note, req.ExpiresAt)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exc)
}

type screeningRequest struct {
	Action string `json:"action"`
}

func (h *Handler) runScreening(w http.ResponseWriter, r *http.Request) {
	var req screeningRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.Action == "" {
		req.Action = "eligibility_screening"
	}
	run, err := h.Service.RunScreening(r.PathValue("id"), req.Action, r.Header.Get("X-Request-Id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (h *Handler) listScreenings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.Service.Store().ListRuns(r.PathValue("id")))
}

func (h *Handler) getScreening(w http.ResponseWriter, r *http.Request) {
	run, err := h.Service.Store().GetRun(r.PathValue("runID"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) confirmScreening(w http.ResponseWriter, r *http.Request) {
	run, err := h.Service.ConfirmScreening(r.PathValue("runID"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

type ruleUpdateRequest struct {
	Rules []rulePayload `json:"rules"`
}

type rulePayload struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Version  int      `json:"version"`
	Depends  []string `json:"depends"`
	Passed   bool     `json:"passed"`
	Message  string   `json:"message"`
}

func (h *Handler) updateRules(w http.ResponseWriter, r *http.Request) {
	var req ruleUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rules := make([]screening.Rule, 0, len(req.Rules))
	for _, rp := range req.Rules {
		rp := rp
		rules = append(rules, staticRule{rp})
	}
	flagged := h.Service.UpdateRules(rules)
	writeJSON(w, http.StatusOK, map[string]any{
		"rule_set_version":   h.Service.Registry().RuleSetVersion(),
		"exceptions_flagged": flagged,
	})
}

func (h *Handler) getRules(w http.ResponseWriter, _ *http.Request) {
	rules := h.Service.Registry().Rules()
	out := make([]map[string]any, 0, len(rules))
	for _, rule := range rules {
		out = append(out, map[string]any{
			"id": rule.ID(), "name": rule.Name(), "category": rule.Category(),
			"version": rule.Version(), "depends_on": rule.DependsOn(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rule_set_version": h.Service.Registry().RuleSetVersion(),
		"rules":            out,
	})
}

func (h *Handler) listProxyRecords(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.Proxy.Recorder().List())
}

func (h *Handler) replayRecord(w http.ResponseWriter, r *http.Request) {
	ev, err := h.Proxy.Replay(r.PathValue("recordID"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (h *Handler) listReplays(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.Proxy.Recorder().Replays())
}

type staticRule struct{ p rulePayload }

func (s staticRule) ID() string          { return s.p.ID }
func (s staticRule) Name() string        { return s.p.Name }
func (s staticRule) Category() string    { return s.p.Category }
func (s staticRule) Version() int        { return s.p.Version }
func (s staticRule) DependsOn() []string { return s.p.Depends }
func (s staticRule) Eval(_ screening.ApplicationFields) (bool, string) {
	return s.p.Passed, s.p.Message
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, screening.ErrNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, screening.ErrImmutable):
		writeError(w, http.StatusConflict, err)
	case errors.Is(err, screening.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err)
	default:
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
	}
}
