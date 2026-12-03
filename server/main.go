// Command server is a local data simulator for the mail HTML previewer.
// It serves the static web UI and mock API responses aligned with the
// page structure: an email list, email detail, link summaries and commit
// receipts. Query parameter "simulate=empty|error" forces empty results
// or error feedback for testing.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Email struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Subject string `json:"subject"`
	Date    string `json:"date"`
	Folder  string `json:"folder"`
}

type EmailDetail struct {
	Email
	HTML string `json:"html"`
}

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// simulated reports whether the request asks for a simulated outcome.
func simulated(r *http.Request) string {
	return r.URL.Query().Get("simulate")
}

func main() {
	mux := http.NewServeMux()
	store := newReceiptStore()

	mux.HandleFunc("GET /api/emails", handleList)
	mux.HandleFunc("GET /api/emails/{id}", handleDetail)
	mux.HandleFunc("GET /api/links/summary", handleLinkSummary)
	mux.HandleFunc("POST /api/resources/check", handleResourceCheck)
	mux.HandleFunc("POST /api/commit", store.handleCommit)
	mux.HandleFunc("GET /api/commit/{id}", store.handleCommitStatus)

	mux.Handle("/", http.FileServer(http.Dir("web")))

	addr := "127.0.0.1:8787"
	log.Printf("mail preview simulator listening on http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func handleList(w http.ResponseWriter, r *http.Request) {
	switch simulated(r) {
	case "empty":
		writeJSON(w, http.StatusOK, []Email{})
		return
	case "error":
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "simulated list failure"})
		return
	}
	out := make([]Email, 0, len(sampleEmails))
	for _, d := range sampleEmails {
		out = append(out, d.Email)
	}
	writeJSON(w, http.StatusOK, out)
}

func handleDetail(w http.ResponseWriter, r *http.Request) {
	if simulated(r) == "error" {
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "simulated detail failure"})
		return
	}
	id := r.PathValue("id")
	for _, d := range sampleEmails {
		if d.ID == id {
			writeJSON(w, http.StatusOK, d)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, apiError{Error: "email not found"})
}

// handleLinkSummary returns a mock target summary. The previewer never
// navigates to external links; it only shows this summary.
func handleLinkSummary(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("url")
	if target == "" {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "missing url"})
		return
	}
	if simulated(r) == "error" {
		writeJSON(w, http.StatusBadGateway, apiError{Error: "simulated summary failure"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"url":     target,
		"title":   "模拟摘要：" + target,
		"verdict": linkVerdict(target),
		"note":    "目标未被访问；摘要由本地数据模拟器生成。",
	})
}

func linkVerdict(target string) string {
	lower := strings.ToLower(target)
	for _, bad := range []string{"evil", "phish", "malware", "track"} {
		if strings.Contains(lower, bad) {
			return "suspicious"
		}
	}
	if strings.HasPrefix(lower, "http://") {
		return "insecure"
	}
	return "unknown"
}

// resourceVerdict classifies a resource URL found in an email body.
// "missing" means the resource does not exist (缺资源); "blocked" means
// it exists but policy forbids loading it (策略阻断).
func resourceVerdict(target string) string {
	if strings.Contains(target, "/api/missing/") {
		return "missing"
	}
	return "blocked"
}

// handleResourceCheck lets the previewer classify resource URLs before
// rendering, so missing resources and policy-blocked ones are labelled
// differently in the UI.
func handleResourceCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URLs []string `json:"urls"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "urls required"})
		return
	}
	out := map[string]string{}
	for _, u := range body.URLs {
		out[u] = resourceVerdict(u)
	}
	writeJSON(w, http.StatusOK, map[string]any{"verdicts": out})
}

// receiptStore tracks commit receipts for imported/replayed records.
// A record stays unconfirmed until its receipt arrives.
type receiptStore struct {
	mu       sync.Mutex
	receipts map[string]string
}

func newReceiptStore() *receiptStore {
	return &receiptStore{receipts: map[string]string{}}
}

func (s *receiptStore) handleCommit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "ids required"})
		return
	}
	if r.URL.Query().Get("simulate") == "error" {
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "simulated commit failure"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for _, id := range body.IDs {
		receipt := "rcpt-" + id + "-" + time.Now().UTC().Format("20060102150405.000")
		s.receipts[id] = receipt
		out[id] = receipt
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipts": out})
}

func (s *receiptStore) handleCommitStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt, ok := s.receipts[r.PathValue("id")]
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"confirmed": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"confirmed": true, "receipt": receipt})
}
