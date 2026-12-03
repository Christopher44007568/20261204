// Package mockapi provides a local HTTP mock that demonstrates the
// "empty result" contract of an email-template security service. The
// server makes no outbound calls; every response is synthesized locally.
package mockapi

import (
	"encoding/json"
	"net/http"
	"time"
)

// EmptySample is the canonical empty scan response. Status fields are
// explicit so clients never have to infer success from an empty list.
type EmptySample struct {
	Status        string         `json:"status"`
	StatusCode    int            `json:"status_code"`
	State         string         `json:"state"`
	Message       string         `json:"message"`
	TemplateID    string         `json:"template_id"`
	TotalIssues   int            `json:"total_issues"`
	Remaining     int            `json:"remaining_issues"`
	Issues        []any          `json:"issues"`
	Categories    map[string]int `json:"categories"`
	Offline       bool           `json:"offline"`
	ExternalCalls int            `json:"external_calls_made"`
	ServerTime    string         `json:"server_time"`
}

// NewSample builds a fresh empty-result envelope for the given template.
func NewSample(templateID string) EmptySample {
	return EmptySample{
		Status:        "ok",
		StatusCode:    http.StatusOK,
		State:         "clean",
		Message:       "mock 服务样例：未发现问题（空结果），状态明确为 clean",
		TemplateID:    templateID,
		TotalIssues:   0,
		Remaining:     0,
		Issues:        []any{},
		Categories:    map[string]int{},
		Offline:       true,
		ExternalCalls: 0,
		ServerTime:    time.Now().UTC().Format(time.RFC3339),
	}
}

// NewHandler returns the mock router. All endpoints are local-only and
// never perform network access.
func NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status": "ok", "state": "ready", "offline": "true",
		})
	})
	mux.HandleFunc("/api/v1/templates/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
				"status": "error", "state": "rejected",
				"message": "仅接受 POST", "status_code": 405,
			})
			return
		}
		var req struct {
			TemplateID string `json:"template_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.TemplateID == "" {
			req.TemplateID = "unknown-template"
		}
		writeJSON(w, http.StatusOK, NewSample(req.TemplateID))
	})
	mux.HandleFunc("/api/v1/templates/scan/empty", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, NewSample("sample-empty"))
	})
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
