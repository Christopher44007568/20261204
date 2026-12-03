package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"a11yremediation/internal/remediation"
)

func newTestServer(t *testing.T) (*httptest.Server, *remediation.Service, *FaultPolicy) {
	t.Helper()
	svc := remediation.NewService()
	faults := NewFaultPolicy()
	server := httptest.NewServer(NewServer(svc, faults).Handler())
	t.Cleanup(server.Close)
	return server, svc, faults
}

func doJSON(t *testing.T, method, url string, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http do: %v", err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	raw := new(bytes.Buffer)
	_, _ = raw.ReadFrom(resp.Body)
	if len(raw.Bytes()) > 0 {
		if err := json.Unmarshal(raw.Bytes(), &decoded); err != nil {
			t.Fatalf("decode %q: %v", raw.String(), err)
		}
	}
	return resp.StatusCode, decoded
}

func TestExplicitStatusMapping(t *testing.T) {
	server, _, _ := newTestServer(t)

	status, body := doJSON(t, http.MethodPost, server.URL+"/api/v1/plans", `{"name":""}`)
	if status != http.StatusBadRequest || body["code"] != "VALIDATION_ERROR" {
		t.Fatalf("expected 400 VALIDATION_ERROR, got %d %v", status, body)
	}

	_, created := doJSON(t, http.MethodPost, server.URL+"/api/v1/plans", `{"name":"P1"}`)
	planID := created["id"].(string)
	status, body = doJSON(t, http.MethodPost, server.URL+"/api/v1/plans/"+planID+"/items",
		`{"findingId":"missing","requiredSteps":1,"requiredEvidence":1}`)
	if status != http.StatusNotFound || body["code"] != "NOT_FOUND" {
		t.Fatalf("expected 404 NOT_FOUND, got %d %v", status, body)
	}

	status, body = doJSON(t, http.MethodGet, server.URL+"/api/v1/plans/unknown", "")
	if status != http.StatusNotFound || body["code"] != "NOT_FOUND" {
		t.Fatalf("expected 404, got %d %v", status, body)
	}

	// 空计划关闭被阻止。
	status, body = doJSON(t, http.MethodPost, server.URL+"/api/v1/plans/"+planID+"/close", `{}`)
	if status != http.StatusConflict || body["code"] != "CLOSE_BLOCKED" {
		t.Fatalf("expected 409 CLOSE_BLOCKED, got %d %v", status, body)
	}
}

func TestFaultInjectionReturnsRetryable503(t *testing.T) {
	server, _, faults := newTestServer(t)
	faults.InjectFailures(http.MethodGet, "/api/v1/health", 2)

	for i := 0; i < 2; i++ {
		status, body := doJSON(t, http.MethodGet, server.URL+"/api/v1/health", "")
		if status != http.StatusServiceUnavailable {
			t.Fatalf("attempt %d: expected 503, got %d", i+1, status)
		}
		if body["retryable"] != true || body["code"] != "TEMPORARILY_UNAVAILABLE" {
			t.Fatalf("attempt %d: expected retryable explicit status, got %v", i+1, body)
		}
	}
	status, body := doJSON(t, http.MethodGet, server.URL+"/api/v1/health", "")
	if status != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("expected recovery 200, got %d %v", status, body)
	}
}

func TestEndToEndPlanFlowOverHTTP(t *testing.T) {
	server, _, _ := newTestServer(t)

	_, findingBody := doJSON(t, http.MethodPost, server.URL+"/api/v1/findings",
		`{"page":"/home","severity":"critical","wcag":"2.1.1","title":"键盘陷阱"}`)
	findingID := findingBody["id"].(string)

	_, planBody := doJSON(t, http.MethodPost, server.URL+"/api/v1/plans", `{"name":"整改计划"}`)
	planID := planBody["id"].(string)

	_, itemBody := doJSON(t, http.MethodPost, server.URL+"/api/v1/plans/"+planID+"/items",
		`{"findingId":"`+findingID+`","requiredSteps":1,"requiredEvidence":1}`)
	itemID := itemBody["id"].(string)

	_, stepBody := doJSON(t, http.MethodPost,
		server.URL+"/api/v1/plans/"+planID+"/items/"+itemID+"/steps",
		`{"description":"修复焦点顺序","owner":"dev"}`)
	stepID := stepBody["id"].(string)

	status, _ := doJSON(t, http.MethodPut,
		server.URL+"/api/v1/plans/"+planID+"/items/"+itemID+"/steps/"+stepID,
		`{"description":"修复焦点顺序","owner":"dev","done":true}`)
	if status != http.StatusOK {
		t.Fatalf("update step status %d", status)
	}

	_, evidenceBody := doJSON(t, http.MethodPost,
		server.URL+"/api/v1/plans/"+planID+"/items/"+itemID+"/evidence",
		`{"kind":"screenshot","reference":"shot-1"}`)
	evidenceID := evidenceBody["id"].(string)

	status, reviewBody := doJSON(t, http.MethodPost,
		server.URL+"/api/v1/plans/"+planID+"/items/"+itemID+"/reviews",
		`{"reviewer":"qa","passed":false,"comment":"焦点仍丢失"}`)
	if status != http.StatusUnprocessableEntity || reviewBody["code"] != "REVIEW_FAILED" {
		t.Fatalf("expected 422 REVIEW_FAILED, got %d %v", status, reviewBody)
	}

	status, _ = doJSON(t, http.MethodPost, server.URL+"/api/v1/plans/"+planID+"/close", `{}`)
	if status != http.StatusConflict {
		t.Fatalf("failed review must block close, got %d", status)
	}

	// 重新提交证据、复核通过后关闭。
	doJSON(t, http.MethodPost,
		server.URL+"/api/v1/plans/"+planID+"/items/"+itemID+"/evidence",
		`{"kind":"screenshot","reference":"shot-2"}`)
	status, _ = doJSON(t, http.MethodPost,
		server.URL+"/api/v1/plans/"+planID+"/items/"+itemID+"/reviews",
		`{"reviewer":"qa","passed":true,"comment":"确认修复"}`)
	if status != http.StatusOK {
		t.Fatalf("passing review status %d", status)
	}
	status, closed := doJSON(t, http.MethodPost, server.URL+"/api/v1/plans/"+planID+"/close", `{}`)
	if status != http.StatusOK || closed["status"] != "closed" {
		t.Fatalf("expected closed, got %d %v", status, closed)
	}

	// 删除证据接口级联并返回明确状态。
	status, removed := doJSON(t, http.MethodDelete, server.URL+"/api/v1/evidence/"+evidenceID, "")
	if status != http.StatusOK || removed["status"] != "pending_review" {
		t.Fatalf("expected pending_review result, got %d %v", status, removed)
	}
}
