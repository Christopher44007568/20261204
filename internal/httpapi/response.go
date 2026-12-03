package httpapi

import (
	"encoding/json"
	"net/http"
	"time"
)

// Envelope is the conventional wrapper emitted by every handler. Stable
// field names make responses easy to assert in repeated tests.
type Envelope struct {
	OK        bool        `json:"ok"`
	RequestID string      `json:"requestId"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data,omitempty"`
	Error     *ErrorBody  `json:"error,omitempty"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, body Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (api *API) ok(w http.ResponseWriter, data interface{}) {
	writeJSON(w, http.StatusOK, Envelope{
		OK:        true,
		RequestID: api.nextRequestID(),
		Timestamp: api.clock().UTC(),
		Data:      data,
	})
}

func (api *API) fail(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, Envelope{
		OK:        false,
		RequestID: api.nextRequestID(),
		Timestamp: api.clock().UTC(),
		Error:     &ErrorBody{Code: code, Message: message},
	})
}

func decode(r *http.Request, target interface{}) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
