package api

import (
	"encoding/json"
	"net/http"

	"embedmediator/internal/embedgroup"
	"embedmediator/internal/mediator"
)

// Handler exposes the mediator and embed-group services over HTTP.
type Handler struct {
	broker *mediator.Broker
	group  *embedgroup.Service
}

// New builds an API Handler over the given services.
func New(broker *mediator.Broker, group *embedgroup.Service) *Handler {
	return &Handler{broker: broker, group: group}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func decodeJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst)
}

type errorBody struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, errorBody{Error: err.Error()})
}
