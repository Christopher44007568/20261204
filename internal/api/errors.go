package api

import (
	"encoding/json"
	"net/http"
	"time"
)

// Error codes returned by the data service. They are part of the wire
// contract and must stay stable for the web gateway.
const (
	CodeTimeout      = "upstream_timeout"
	CodeUnreachable  = "upstream_unreachable"
	CodeUpstream     = "upstream_error"
	CodePolicyDenied = "policy_denied"
	CodeBadRequest   = "bad_request"
	CodeInternal     = "internal_error"
)

// FailureResponse is the single error envelope used by every handler.
// The explicit Timeout/Duration fields let operators locate which hop
// exceeded its budget without scraping logs.
type FailureResponse struct {
	OK          bool   `json:"ok"`
	Code        string `json:"code"`
	Message     string `json:"message"`
	RequestID   string `json:"requestId,omitempty"`
	Upstream    string `json:"upstream,omitempty"`
	Timeout     bool   `json:"timeout"`
	DurationMS  int64  `json:"durationMs"`
	ElapsedMS   int64  `json:"elapsedMs,omitempty"`
	ElapsedUS   int64  `json:"elapsedUs,omitempty"`
	Retryable   bool   `json:"retryable"`
	ServiceTime string `json:"serviceTime"`
}

func writeFailure(w http.ResponseWriter, status int, fr FailureResponse) {
	if fr.ServiceTime == "" {
		fr.ServiceTime = time.Now().UTC().Format(time.RFC3339Nano)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(fr)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
