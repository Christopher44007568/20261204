// Package httpapi exposes the loan workflow service over HTTP.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"museoloan/loan"
)

// Server wires the loan service to HTTP handlers.
type Server struct {
	svc *loan.Service
	mux *http.ServeMux
}

// NewServer builds the HTTP handler for a loan service.
func NewServer(svc *loan.Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("POST /applications", s.create)
	s.mux.HandleFunc("GET /applications/{id}", s.get)
	s.mux.HandleFunc("GET /applications/{id}/versions/{version}", s.payload)
	s.mux.HandleFunc("POST /applications/{id}/exhibits", s.addExhibit)
	s.mux.HandleFunc("DELETE /applications/{id}/exhibits/{exhibitId}", s.removeExhibit)
	s.mux.HandleFunc("POST /applications/{id}/draft/transports", s.stageTransport)
	s.mux.HandleFunc("POST /applications/{id}/draft/commit", s.commitDraft)
	s.mux.HandleFunc("DELETE /applications/{id}/draft", s.cancelDraft)
	s.mux.HandleFunc("POST /applications/{id}/submit", s.submit)
	s.mux.HandleFunc("GET /applications/{id}/recovery", s.listRecovery)
	s.mux.HandleFunc("POST /recovery/{taskId}/recover", s.recoverTask)
}

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeError(w http.ResponseWriter, err error) {
	status, code := statusFor(err)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{Error: err.Error(), Code: code})
}

func statusFor(err error) (int, string) {
	switch {
	case errors.Is(err, loan.ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, loan.ErrConflict):
		return http.StatusConflict, "version_conflict"
	case errors.Is(err, loan.ErrValidation):
		return http.StatusBadRequest, "validation"
	case errors.Is(err, loan.ErrState):
		return http.StatusUnprocessableEntity, "invalid_state"
	case errors.Is(err, loan.ErrNoDraft):
		return http.StatusNotFound, "no_draft"
	case errors.Is(err, loan.ErrDuplicateExhibit):
		return http.StatusConflict, "duplicate_exhibit"
	case errors.Is(err, loan.ErrRecoveryDone):
		return http.StatusConflict, "recovery_done"
	default:
		return http.StatusInternalServerError, "internal"
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errors.Join(loan.ErrValidation, err)
	}
	return nil
}

func joinValidation(err error) error { return errors.Join(loan.ErrValidation, err) }

func baseVersion(r *http.Request) (int, error) {
	value := r.Header.Get("X-Base-Version")
	if value == "" {
		value = r.URL.Query().Get("baseVersion")
	}
	if value == "" {
		return 0, errors.New("X-Base-Version header is required")
	}
	version, err := strconv.Atoi(value)
	if err != nil || version < 0 {
		return 0, errors.New("X-Base-Version must be a non-negative integer")
	}
	return version, nil
}

func idempotencyKey(r *http.Request) string {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		key = r.URL.Query().Get("idempotencyKey")
	}
	return strings.TrimSpace(key)
}

type exhibitDTO struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Category   string   `json:"category"`
	Transports []string `json:"transports"`
}

func toExhibit(d exhibitDTO) loan.Exhibit {
	modes := make([]loan.TransportMode, 0, len(d.Transports))
	for _, mode := range d.Transports {
		modes = append(modes, loan.TransportMode(mode))
	}
	return loan.Exhibit{
		ID: d.ID, Title: d.Title,
		Category: loan.CollectionCategory(d.Category), Transports: modes,
	}
}

type createRequest struct {
	ID       string       `json:"id"`
	Exhibits []exhibitDTO `json:"exhibits"`
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	exhibits := make([]loan.Exhibit, 0, len(req.Exhibits))
	for _, dto := range req.Exhibits {
		exhibits = append(exhibits, toExhibit(dto))
	}
	app, err := s.svc.CreateApplication(req.ID, exhibits)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, app)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	app, err := s.svc.GetApplication(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) payload(w http.ResponseWriter, r *http.Request) {
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		writeError(w, errors.Join(loan.ErrValidation, err))
		return
	}
	payload, err := s.svc.GetPayload(r.PathValue("id"), version)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}
