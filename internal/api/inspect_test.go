package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sandbox-download-gateway/internal/policy"
)

func testHandler() InspectHandler {
	return InspectHandler{
		Policy: policy.Config{
			AllowedMIMEs:   map[string]bool{"application/pdf": true},
			MaxSizeBytes:   1024,
			AllowedOrigins: map[string]bool{"null": true},
			RequireDigest:  true,
		},
		Upstream:      SimulatedUpstream{},
		UpstreamLimit: 200 * time.Millisecond,
	}
}

func doInspect(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/downloads/inspect", strings.NewReader(body))
	rec := httptest.NewRecorder()
	testHandler().ServeHTTP(rec, req)
	return rec
}

func TestInspectSuccess(t *testing.T) {
	body := `{"requestId":"r-ok","sandboxId":"sbx","origin":"null","filename":"a.pdf",
"mime":"application/pdf","size":10,"sha256":"deadbeef","expectedSha256":"deadbeef"}`
	rec := doInspect(t, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp InspectResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK || !resp.Decision.Allowed {
		t.Fatalf("expected approval, got %+v", resp)
	}
	if resp.Upstream != "simulated-scanner" || resp.DurationMS < 0 {
		t.Fatalf("missing diagnostics: %+v", resp)
	}
}

func TestInspectPolicyDenialIsNotAnError(t *testing.T) {
	body := `{"requestId":"r-deny","sandboxId":"sbx","origin":"null","filename":"a.exe",
"mime":"application/x-msdownload","size":10,"sha256":"a","expectedSha256":"a"}`
	rec := doInspect(t, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp InspectResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.OK || resp.Decision.Allowed || len(resp.Decision.Violations) == 0 {
		t.Fatalf("expected policy denial, got %+v", resp)
	}
}

func TestInspectBadRequest(t *testing.T) {
	rec := doInspect(t, "{not-json")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
	var fr FailureResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &fr); err != nil {
		t.Fatal(err)
	}
	if fr.OK || fr.Code != CodeBadRequest || fr.Timeout {
		t.Fatalf("unexpected body: %+v", fr)
	}
}

type stubUpstream struct {
	err error
}

func (s stubUpstream) Name() string { return "stub" }
func (s stubUpstream) Check(_ context.Context, _ string) error {
	return s.err
}

func TestInspectTimeoutIsLocated(t *testing.T) {
	handler := testHandler()
	handler.Upstream = stubUpstream{err: &TimeoutError{
		Upstream: "stub", Elapsed: 250 * time.Millisecond, Budget: 200 * time.Millisecond,
	}}
	body := bytes.NewBufferString(`{"requestId":"r-timeout","sandboxId":"sbx","origin":"null",
"filename":"a.pdf","mime":"application/pdf","size":1,"sha256":"a","expectedSha256":"a"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/downloads/inspect", body)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d", rec.Code)
	}
	var fr FailureResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &fr); err != nil {
		t.Fatal(err)
	}
	if !fr.Timeout || fr.Code != CodeTimeout || fr.Upstream != "stub" || !fr.Retryable {
		t.Fatalf("timeout not located correctly: %+v", fr)
	}
	if fr.ElapsedUS <= 0 {
		t.Fatalf("missing elapsed diagnostics: %+v", fr)
	}
}

func TestInspectSimulatedUpstreamHonoursDeadline(t *testing.T) {
	body := `{"requestId":"r-upstream-timeout","sandboxId":"sbx","origin":"null",
"filename":"a.pdf","mime":"application/pdf","size":1,"sha256":"a","expectedSha256":"a"}`
	start := time.Now()
	rec := doInspect(t, body)
	elapsed := time.Since(start)

	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if elapsed > time.Second {
		t.Fatalf("deadline not enforced, waited %s", elapsed)
	}
	var fr FailureResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &fr); err != nil {
		t.Fatal(err)
	}
	if !fr.Timeout || fr.Upstream != "simulated-scanner" {
		t.Fatalf("expected simulated timeout, got %+v", fr)
	}
}
