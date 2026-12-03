package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"compliance-training/internal/compliance"
)

type Server struct {
	service *compliance.Service
	mux     *http.ServeMux
}

type apiResponse struct {
	Data  any                     `json:"data,omitempty"`
	Mock  map[string]any          `json:"mock"`
	Error *compliance.DomainError `json:"error,omitempty"`
}

func New(service *compliance.Service) http.Handler {
	s := &Server{service: service, mux: http.NewServeMux()}
	s.routes()
	return s.aliasMiddleware(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.health)
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /", s.index)
	s.mux.HandleFunc("GET /api/v1/roles", s.roles)
	s.mux.HandleFunc("GET /api/v1/people", s.people)
	s.mux.HandleFunc("GET /api/v1/training-versions", s.trainingVersions)
	s.mux.HandleFunc("POST /api/v1/training-versions", s.publishVersion)
	s.mux.HandleFunc("GET /api/v1/checklists", s.checklistsByRole)
	s.mux.HandleFunc("GET /api/v1/checklists/{personID}", s.checklist)
	s.mux.HandleFunc("GET /api/v1/history", s.history)
	s.mux.HandleFunc("GET /api/v1/evidence", s.evidenceList)
	s.mux.HandleFunc("POST /api/v1/evidence", s.addEvidence)
	s.mux.HandleFunc("GET /api/v1/evidence/{evidenceID}", s.evidence)
	s.mux.HandleFunc("DELETE /api/v1/evidence/{evidenceID}", s.deleteEvidence)
	s.mux.HandleFunc("GET /api/v1/confirmations/{confirmationID}", s.confirmation)
	s.mux.HandleFunc("POST /api/v1/confirmations/{confirmationID}/complete", s.complete)
	s.mux.HandleFunc("POST /api/v1/confirmations/{confirmationID}/cancel", s.cancel)
	s.mux.HandleFunc("POST /api/v1/confirmations/{confirmationID}/unload", s.unload)
	s.mux.HandleFunc("POST /api/v1/confirmations/{confirmationID}/results", s.recordResult)
	s.mux.HandleFunc("POST /api/v1/confirmations/bulk-complete", s.batchComplete)
	s.mux.HandleFunc("GET /api/v1/reminders", s.reminders)
	s.mux.HandleFunc("POST /api/v1/reminders/dispatch", s.dispatchReminders)
	s.mux.HandleFunc("GET /api/v1/audit", s.audit)
}

func (s *Server) aliasMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/api/v1/") {
			clone := r.Clone(r.Context())
			u := *r.URL
			u.Path = "/api/v1/" + strings.TrimPrefix(path, "/api/")
			clone.URL = &u
			next.ServeHTTP(w, clone)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func mockMeta() map[string]any {
	return map[string]any{
		"mode":               "deterministic",
		"seed":               "20261204",
		"stable_identifiers": true,
		"flow":               "compliance-training-confirmation",
	}
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Mock-Mode", "deterministic")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResponse{Data: data, Mock: mockMeta()})
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	domainErr := &compliance.DomainError{
		Code:    "internal_error",
		Message: "compliance training confirmation failed",
		Reason:  "an unexpected error occurred",
	}
	var de *compliance.DomainError
	if errors.As(err, &de) {
		domainErr = de
	} else {
		domainErr.Reason = err.Error()
	}
	status := errorStatus(domainErr.Code)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Mock-Mode", "deterministic")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResponse{Error: domainErr, Mock: mockMeta()})
}

func errorStatus(code string) int {
	switch code {
	case "not_found", "person_not_found", "training_version_not_found", "evidence_not_found", "completer_not_found":
		return http.StatusNotFound
	case "validation_error", "evidence_required", "batch_evidence_required", "evidence_invalid", "evidence_mismatch", "role_not_applicable":
		return http.StatusUnprocessableEntity
	case "version_conflict", "training_version_expired", "task_cancelled", "confirmation_expired", "already_completed", "nothing_to_complete":
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return compliance.NewError("validation_error", "invalid JSON request", err.Error())
	}
	return nil
}

func queryTime(r *http.Request, key string) (time.Time, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, compliance.NewError("validation_error", "invalid timestamp", key+" must be an RFC3339 timestamp")
	}
	return t, nil
}

func pathValue(r *http.Request, key string) string {
	value, err := url.PathUnescape(r.PathValue(key))
	if err != nil {
		return r.PathValue(key)
	}
	return value
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"service": "compliance-training-confirmation",
		"mock":    true,
		"endpoints": []string{
			"GET /api/v1/people",
			"GET /api/v1/training-versions",
			"POST /api/v1/training-versions",
			"GET /api/v1/checklists?role=...",
			"GET /api/v1/checklists/{person_id}",
			"GET /api/v1/history?person_id=...&version_id=...",
			"POST /api/v1/evidence",
			"POST /api/v1/confirmations/{id}/complete",
			"POST /api/v1/confirmations/{id}/cancel",
			"POST /api/v1/confirmations/{id}/unload",
			"POST /api/v1/confirmations/{id}/results",
			"POST /api/v1/confirmations/bulk-complete",
			"POST /api/v1/reminders/dispatch",
			"GET /api/v1/audit",
		},
		"error_format": map[string]string{
			"code":    "stable machine-readable code",
			"message": "short explanation",
			"reason":  "why the operation was rejected",
		},
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "mock": true, "seed": "20261204"})
}

func (s *Server) roles(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, []string{
		string(compliance.RoleEmployee),
		string(compliance.RoleManager),
		string(compliance.RoleFinance),
	})
}

func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.service.ListPeople())
}

func (s *Server) trainingVersions(w http.ResponseWriter, r *http.Request) {
	activeOnly := r.URL.Query().Get("active_only") == "true"
	s.writeJSON(w, http.StatusOK, s.service.ListVersions(activeOnly))
}

func (s *Server) publishVersion(w http.ResponseWriter, r *http.Request) {
	var req compliance.PublishVersionRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	result, err := s.service.PublishVersion(req)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, result)
}

func (s *Server) checklist(w http.ResponseWriter, r *http.Request) {
	personID := pathValue(r, "personID")
	result, err := s.service.Checklist(personID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) checklistsByRole(w http.ResponseWriter, r *http.Request) {
	role := compliance.Role(strings.TrimSpace(r.URL.Query().Get("role")))
	if role == "" {
		s.writeError(w, compliance.NewError("validation_error", "checklist query is incomplete", "role is required when no person path is supplied"))
		return
	}
	valid := role == compliance.RoleEmployee || role == compliance.RoleManager || role == compliance.RoleFinance
	if !valid {
		s.writeError(w, compliance.NewError("validation_error", "unsupported role", "role must be employee, manager or finance"))
		return
	}
	out := make([]*compliance.Checklist, 0)
	for _, person := range s.service.ListPeople() {
		if person.Role != role {
			continue
		}
		checklist, err := s.service.Checklist(person.ID)
		if err != nil {
			s.writeError(w, err)
			return
		}
		out = append(out, checklist)
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	personID := strings.TrimSpace(r.URL.Query().Get("person_id"))
	if personID == "" {
		s.writeError(w, compliance.NewError("validation_error", "history query is incomplete", "person_id is required"))
		return
	}
	result, err := s.service.History(personID, strings.TrimSpace(r.URL.Query().Get("version_id")))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) evidenceList(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.service.ListEvidence(strings.TrimSpace(r.URL.Query().Get("person_id"))))
}

func (s *Server) addEvidence(w http.ResponseWriter, r *http.Request) {
	var req compliance.EvidenceRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	result, err := s.service.AddEvidence(req)
	if err != nil {
		s.writeError(w, err)
		return
	}
	status := http.StatusCreated
	if !result.Created {
		status = http.StatusOK
	}
	s.writeJSON(w, status, result)
}

func (s *Server) evidence(w http.ResponseWriter, r *http.Request) {
	ev, err := s.service.Evidence(pathValue(r, "evidenceID"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, ev)
}

func (s *Server) deleteEvidence(w http.ResponseWriter, r *http.Request) {
	if err := s.service.DeleteEvidence(pathValue(r, "evidenceID")); err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) confirmation(w http.ResponseWriter, r *http.Request) {
	c, sources, err := s.service.Confirmation(pathValue(r, "confirmationID"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"confirmation": c, "result_sources": sources})
}

func (s *Server) complete(w http.ResponseWriter, r *http.Request) {
	var req compliance.CompleteRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	c, sources, err := s.service.Complete(pathValue(r, "confirmationID"), req)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"confirmation":   c,
		"result_sources": sources,
		"completed":      c.Status == compliance.StatusCompleted,
	})
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) {
	c, err := s.service.Cancel(pathValue(r, "confirmationID"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, c)
}

func (s *Server) unload(w http.ResponseWriter, r *http.Request) {
	c, err := s.service.Unload(pathValue(r, "confirmationID"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, c)
}

func (s *Server) recordResult(w http.ResponseWriter, r *http.Request) {
	var req compliance.ResultRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	result, err := s.service.RecordResult(pathValue(r, "confirmationID"), req)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) batchComplete(w http.ResponseWriter, r *http.Request) {
	var req compliance.BatchCompleteRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	result, err := s.service.BatchComplete(req)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) reminders(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.service.Reminders())
}

func (s *Server) dispatchReminders(w http.ResponseWriter, r *http.Request) {
	at, err := queryTime(r, "at")
	if err != nil {
		s.writeError(w, err)
		return
	}
	if r.ContentLength > 0 {
		var body struct {
			At time.Time `json:"at"`
		}
		if err := decodeJSON(r, &body); err != nil {
			s.writeError(w, err)
			return
		}
		if !body.At.IsZero() {
			at = body.At
		}
	}
	result, err := s.service.DispatchReminders(at)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.service.AuditEvents(strings.TrimSpace(r.URL.Query().Get("confirmation_id"))))
}
