package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pubcheck/internal/domain"
	"pubcheck/internal/exporter"
	"pubcheck/internal/store"
)

func newTestAPI(t *testing.T) (*API, *store.Store, http.Handler) {
	t.Helper()
	clock := func() time.Time {
		return time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	}
	st := store.New(clock, exporter.FileExporter{}, t.TempDir())
	api := New(st, clock, t.TempDir())
	return api, st, api.Handler()
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("response was not json: %v", err)
	}
	return rec.Code, decoded
}

func TestEnvelopeConventionalFields(t *testing.T) {
	_, _, handler := newTestAPI(t)
	status, body := doJSON(t, handler, http.MethodGet, "/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	for _, field := range []string{"ok", "requestId", "timestamp", "data"} {
		if _, ok := body[field]; !ok {
			t.Fatalf("envelope missing field %s: %v", field, body)
		}
	}
	if body["ok"] != true || body["requestId"] != "req-0001" {
		t.Fatalf("unexpected envelope: %v", body)
	}
}

func TestWorkflowThroughHTTP(t *testing.T) {
	_, _, handler := newTestAPI(t)
	payload := map[string]any{
		"id":    "doc-http",
		"title": "http workflow",
		"blocks": []map[string]any{
			{"id": "b1", "kind": "body", "label": "intro", "content": "Licensed under MIT License. Reach https://example.com for info."},
		},
		"releaseNote": map[string]any{
			"version": "1.0.0", "date": "2026-12-04",
			"summary": "complete release note summary text",
		},
	}
	status, body := doJSON(t, handler, http.MethodPost, "/api/documents", payload)
	if status != http.StatusOK || body["ok"] != true {
		t.Fatalf("create document failed: %v", body)
	}
	for _, checkType := range []string{
		domain.CheckCopyright, domain.CheckLink,
		domain.CheckSensitive, domain.CheckReleaseNote,
	} {
		status, body = doJSON(t, handler, http.MethodPost, "/api/documents/doc-http/checks/"+checkType, nil)
		if status != http.StatusOK {
			t.Fatalf("check %s failed: %v", checkType, body)
		}
	}
	status, body = doJSON(t, handler, http.MethodPost, "/api/documents/doc-http/packages", nil)
	if status != http.StatusOK {
		t.Fatalf("build package: %v", body)
	}
	pkgData := body["data"].(map[string]any)
	packageID := pkgData["id"].(string)
	if pkgData["versionFingerprint"] == "" || pkgData["checkedAt"] == "" {
		t.Fatal("package must record fingerprint and check time")
	}
	status, body = doJSON(t, handler, http.MethodPost,
		"/api/documents/doc-http/packages/"+packageID+"/export", map[string]any{})
	if status != http.StatusOK || body["ok"] != true {
		t.Fatalf("export failed: %v", body)
	}
	exported := body["data"].(map[string]any)
	if exported["status"] != "published" || exported["releaseDigest"] == "" {
		t.Fatalf("exported package incomplete: %v", exported)
	}
}

func TestBatchEndpointAndErrorEnvelope(t *testing.T) {
	_, _, handler := newTestAPI(t)
	doJSON(t, handler, http.MethodPost, "/api/documents", map[string]any{
		"id": "doc-batch", "title": "batch",
		"blocks": []map[string]any{
			{"id": "b1", "kind": "body", "label": "intro", "content": "Licensed under MIT License"},
		},
		"releaseNote": map[string]any{
			"version": "1.0.0", "date": "2026-12-04", "summary": "summary long enough here",
		},
	})
	items := []map[string]any{
		{"op": "runCheck", "docId": "doc-batch", "checkType": "copyright"},
		{"op": "runCheck", "docId": "doc-batch", "checkType": "unknown"},
	}
	status, body := doJSON(t, handler, http.MethodPost, "/api/batch", items)
	if status != http.StatusOK {
		t.Fatalf("batch status = %d", status)
	}
	records := body["data"].(map[string]any)["records"].([]any)
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %v", records)
	}
	second := records[1].(map[string]any)
	if second["status"] != "failed" || second["recordId"] == "" {
		t.Fatalf("failed item must carry deterministic record id: %v", second)
	}
	status, body = doJSON(t, handler, http.MethodGet, "/api/documents/missing", nil)
	if status != http.StatusNotFound || body["error"] == nil {
		t.Fatalf("expected structured error envelope, got %d %v", status, body)
	}
}
