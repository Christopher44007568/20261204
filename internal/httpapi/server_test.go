package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"compliance-training/internal/compliance"
)

type testEnvelope struct {
	Data  json.RawMessage         `json:"data"`
	Error *compliance.DomainError `json:"error"`
	Mock  map[string]any          `json:"mock"`
}

func perform(t *testing.T, handler http.Handler, method, path string, body any) (int, testEnvelope) {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var envelope testEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, rec.Body.String())
	}
	return rec.Code, envelope
}

func TestHealthAndAliasRoute(t *testing.T) {
	srv := New(compliance.NewService(compliance.Options{}))
	code, envelope := perform(t, srv, http.MethodGet, "/health", nil)
	if code != http.StatusOK {
		t.Fatalf("health status = %d", code)
	}
	if envelope.Mock["mode"] != "deterministic" {
		t.Fatalf("mock metadata missing: %+v", envelope.Mock)
	}

	code, aliasEnvelope := perform(t, srv, http.MethodGet, "/api/people", nil)
	if code != http.StatusOK || aliasEnvelope.Error != nil {
		t.Fatalf("alias route failed: code=%d error=%+v", code, aliasEnvelope.Error)
	}
}

func TestRoleChecklistAndEvidenceBackedCompletion(t *testing.T) {
	srv := New(compliance.NewService(compliance.Options{}))
	code, envelope := perform(t, srv, http.MethodGet, "/api/v1/checklists/person-1003", nil)
	if code != http.StatusOK {
		t.Fatalf("checklist status = %d, error=%+v", code, envelope.Error)
	}
	var checklist compliance.Checklist
	if err := json.Unmarshal(envelope.Data, &checklist); err != nil {
		t.Fatal(err)
	}
	if checklist.Role != compliance.RoleFinance || len(checklist.Items) != 2 {
		t.Fatalf("unexpected finance checklist: %+v", checklist)
	}
	item := checklist.Items[0]

	code, envelope = perform(t, srv, http.MethodPost, "/api/v1/confirmations/"+item.ConfirmationID+"/complete", map[string]any{})
	if code != http.StatusUnprocessableEntity || envelope.Error == nil {
		t.Fatalf("missing evidence response: code=%d error=%+v", code, envelope.Error)
	}
	if envelope.Error.Code != "evidence_required" || envelope.Error.Reason == "" {
		t.Fatalf("error reason missing: %+v", envelope.Error)
	}

	code, envelope = perform(t, srv, http.MethodPost, "/api/v1/evidence", map[string]any{
		"person_id":           "person-1003",
		"course_id":           item.CourseID,
		"training_version_id": item.TrainingVersionID,
		"kind":                "certificate",
		"reference":           "finance-cert-001",
	})
	if code != http.StatusCreated {
		t.Fatalf("add evidence status = %d, error=%+v", code, envelope.Error)
	}
	var evidenceResult compliance.EvidenceResult
	if err := json.Unmarshal(envelope.Data, &evidenceResult); err != nil {
		t.Fatal(err)
	}
	code, envelope = perform(t, srv, http.MethodPost, "/api/v1/confirmations/"+item.ConfirmationID+"/complete", map[string]any{
		"evidence_id": evidenceResult.Evidence.ID,
	})
	if code != http.StatusOK {
		t.Fatalf("complete status = %d, error=%+v", code, envelope.Error)
	}
	var completion struct {
		Confirmation compliance.Confirmation `json:"confirmation"`
		Completed    bool                    `json:"completed"`
	}
	if err := json.Unmarshal(envelope.Data, &completion); err != nil {
		t.Fatal(err)
	}
	if !completion.Completed || completion.Confirmation.Status != compliance.StatusCompleted {
		t.Fatalf("completion failed: %+v", completion)
	}
	if completion.Confirmation.ExpiresAt == nil {
		t.Fatal("completion expiration date missing")
	}
}
