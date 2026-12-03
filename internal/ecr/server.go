package ecr

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
)

// Server wires the config, store and retry gate to HTTP routes.
type Server struct {
	cfg   *Config
	store *Store
	gate  *failureGate
	mux   *http.ServeMux
}

// NewServer builds the API mux. static is optional; when nil only JSON API
// routes are registered, which keeps handler tests independent of the UI.
func NewServer(cfg *Config, store *Store, static http.Handler) *Server {
	s := &Server{cfg: cfg, store: store, gate: newFailureGate()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/records", s.handleList)
	mux.HandleFunc("POST /api/records", s.handleCreate)
	mux.HandleFunc("GET /api/records/{id}", s.handleGet)
	mux.HandleFunc("PUT /api/records/{id}", s.handleUpdate)
	if static != nil {
		mux.Handle("GET /", static)
	}
	s.mux = mux
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg)
}

func (s *Server) handleList(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.store.List())
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	record, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	idempotencyKey := r.Header.Get("X-Idempotency-Key")
	// X-Simulate-Fail: N makes the first N attempts fail with 503 so the
	// client can exercise retry; later attempts succeed and replay is safe.
	if !s.gate.allow(idempotencyKey, r.Header.Get("X-Simulate-Fail")) {
		writeError(w, http.StatusServiceUnavailable,
			"simulated upstream failure, please retry with the same idempotency key")
		return
	}

	var payload SubmitPayload
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rejected, err := ValidatePayload(s.cfg, payload)
	if err != nil {
		status := http.StatusBadRequest
		writeValidationError(w, status, err.Error(), rejected)
		return
	}

	record := &Record{
		ID:             newID(),
		ChangeType:     payload.ChangeType,
		ObjectKey:      firstNonEmpty(payload.ObjectKey, ObjectKey(payload.ChangeType, payload.Fields["changeObject"])),
		Fields:         payload.Fields,
		Steps:          payload.Steps,
		HistoryNotes:   payload.HistoryNotes,
		IdempotencyKey: idempotencyKey,
	}
	saved, replayed := s.store.Create(record)
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	w.Header().Set("X-Idempotent-Replay", strconv.FormatBool(replayed))
	writeJSON(w, status, saved)
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var payload SubmitPayload
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
	return
	}
	rejected, err := ValidatePayload(s.cfg, payload)
	if err != nil {
		writeValidationError(w, http.StatusBadRequest, err.Error(), rejected)
		return
	}

	record, err := s.store.Update(r.PathValue("id"), payload.BaseVersion,
		payload.Fields, payload.Steps, payload.HistoryNotes)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		var conflict *VersionConflictError
		if errors.As(err, &conflict) {
			w.Header().Set("X-Stored-Version", strconv.Itoa(conflict.StoredVersion))
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func decodeJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeValidationError(w http.ResponseWriter, status int, message string, rejected []string) {
	writeJSON(w, status, map[string]any{"error": message, "rejectedKeys": rejected})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// failureGate tracks how many times each idempotency key has been tried.
type failureGate struct {
	mu      sync.Mutex
	attempts map[string]int
	failFor map[string]int
}

func newFailureGate() *failureGate {
	return &failureGate{attempts: map[string]int{}, failFor: map[string]int{}}
}

func (g *failureGate) allow(key, simulateHeader string) bool {
	if key == "" || simulateHeader == "" {
		return true
	}
	failCount, err := strconv.Atoi(simulateHeader)
	if err != nil || failCount <= 0 {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, configured := g.failFor[key]; !configured {
		g.failFor[key] = failCount
	}
	g.attempts[key]++
	return g.attempts[key] > g.failFor[key]
}
