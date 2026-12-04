package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"l10nsignoff/internal/l10n"
)

// Server exposes the localization sign-off module over HTTP.
type Server struct {
	store *l10n.Store
	mux   *http.ServeMux

	// flaky makes selected operations fail transiently to demonstrate retry.
	flaky map[string]int // key -> number of transient failures still to emit
}

// NewServer wires all sample endpoints.
func NewServer(store *l10n.Store) *Server {
	srv := &Server{store: store, mux: http.NewServeMux(), flaky: map[string]int{}}
	srv.routes()
	return srv
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// FailNext marks an endpoint to return a transient failure n times before
// succeeding, so retry behavior can be verified repeatably.
func (s *Server) FailNext(endpoint string, n int) { s.flaky[endpoint] = n }

func (s *Server) maybeFail(w http.ResponseWriter, endpoint string) bool {
	if s.flaky[endpoint] > 0 {
		s.flaky[endpoint]--
		writeErr(w, &l10n.TransientError{Msg: "temporary failure, please retry"})
		return true
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ve *l10n.ValidationError
	if errors.As(err, &ve) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var ce *l10n.ConflictError
	if errors.As(err, &ce) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	var te *l10n.TransientError
	if errors.As(err, &te) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "retryable": "true"})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
