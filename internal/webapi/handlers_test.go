package webapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"fundscreen/internal/recproxy"
	"fundscreen/internal/screening"
)

func newTestServer(t *testing.T) (*httptest.Server, *screening.Service) {
	t.Helper()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	svc := screening.NewService(screening.NewStore(), screening.NewRegistry(), clock)

	upstream := httptest.NewServer(nil)
	upstreamURL, _ := url.Parse(upstream.URL)
	proxy := recproxy.NewProxy(upstreamURL, recproxy.NewRecorder(nil))

	mux := http.NewServeMux()
	h := New(svc, proxy)
	h.Routes(mux)
	h.RegisterPage(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(func() { server.Close(); upstream.Close() })
	return server, svc
}

func TestEndToEndScreeningFlow(t *testing.T) {
	server, _ := newTestServer(t)
	base := server.URL

	body := `{"id":"app-1","fields":{
		"applicant_type":"enterprise","region":"offshore","project_stage":"commercial",
		"registered_capital":50000,"operating_years":1,"credit_rating":"C",
		"self_funded_ratio":0.1,"prior_grant_count":3,"materials":{}}}`
	resp := post(t, base+"/api/applications", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create app status %d", resp.StatusCode)
	}

	runResp := post(t, base+"/api/applications/app-1/screenings", `{"action":"eligibility_screening"}`)
	if runResp.StatusCode != http.StatusCreated {
		t.Fatalf("run screening status %d", runResp.StatusCode)
	}
	var run screening.ScreeningRun
	decode(t, runResp, &run)
	if run.Evaluation.Eligible {
		t.Fatal("expected ineligible")
	}
	if len(run.Evaluation.Path.FailedRules) < 5 {
		t.Fatalf("expected multiple failing rules listed, got %v", run.Evaluation.Path.FailedRules)
	}

	patchResp := patch(t, base+"/api/applications/app-1/fields", `{"region":"east"}`)
	var patched struct {
		Evaluation screening.Evaluation `json:"evaluation"`
	}
	decode(t, patchResp, &patched)
	if len(patched.Evaluation.Path.RecomputedRules) != 1 ||
		patched.Evaluation.Path.RecomputedRules[0] != "R002" {
		t.Fatalf("region patch must recompute only R002, got %v", patched.Evaluation.Path.RecomputedRules)
	}

	expiry := time.Now().Add(24 * time.Hour).Format(time.RFC3339)
	excBody := `{"id":"exc-1","rule_id":"R006","rule_version":1,"approver":"alice",` +
		`"approval_source":"管委会特批","reference_no":"SP-1","reason":"历史履约良好",` +
		`"expires_at":"` + expiry + `","status":"active"}`
	if resp := post(t, base+"/api/applications/app-1/exceptions", excBody); resp.StatusCode != http.StatusCreated {
		t.Fatalf("grant exception status %d", resp.StatusCode)
	}

	confirmResp := post(t, base+"/api/screenings/"+run.ID+"/confirm", "")
	if confirmResp.StatusCode != http.StatusOK {
		t.Fatalf("confirm status %d", confirmResp.StatusCode)
	}
	var confirmed screening.ScreeningRun
	decode(t, confirmResp, &confirmed)
	if confirmed.Status != screening.RunConfirmed {
		t.Fatalf("expected confirmed, got %s", confirmed.Status)
	}

	post(t, base+"/api/applications/app-1/screenings", `{"action":"eligibility_screening"}`)
	runsResp := get(t, base+"/api/applications/app-1/screenings")
	var runs []screening.ScreeningRun
	decode(t, runsResp, &runs)
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs, got %d", len(runs))
	}
	var stillConfirmed bool
	for _, r := range runs {
		if r.ID == run.ID && r.Status == screening.RunConfirmed && r.ContentHash == confirmed.ContentHash {
			stillConfirmed = true
		}
	}
	if !stillConfirmed {
		t.Fatal("confirmed run was rewritten by the later screening")
	}

	if resp := get(t, base+"/ui/applications/app-1"); resp.StatusCode != http.StatusOK {
		t.Fatalf("result page status %d", resp.StatusCode)
	}
	if resp := get(t, base+"/app.js"); resp.StatusCode != http.StatusOK {
		t.Fatalf("static js status %d", resp.StatusCode)
	}
}

func TestUploadMaterialSurvivesRegionSwitch(t *testing.T) {
	server, _ := newTestServer(t)
	post(t, server.URL+"/api/applications", `{"id":"app-2","fields":{"applicant_type":"enterprise","region":"east","credit_rating":"AA","self_funded_ratio":0.5}}`)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("type", "business_license")
	part, _ := writer.CreateFormFile("file", "license.pdf")
	_, _ = part.Write([]byte("license-content"))
	_ = writer.Close()

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/applications/app-2/materials", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status %d", resp.StatusCode)
	}
	resp.Body.Close()

	patch(t, server.URL+"/api/applications/app-2/fields", `{"region":"west"}`)
	appResp := get(t, server.URL+"/api/applications/app-2")
	var app screening.Application
	decode(t, appResp, &app)
	if _, ok := app.Fields.Materials["business_license"]; !ok {
		t.Fatal("material lost after region switch")
	}
}

func TestGrantExceptionValidation(t *testing.T) {
	server, _ := newTestServer(t)
	post(t, server.URL+"/api/applications", `{"id":"app-3","fields":{"region":"east"}}`)
	resp := post(t, server.URL+"/api/applications/app-3/exceptions",
		`{"id":"bad","rule_id":"R002","rule_version":1,"approval_source":""}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing source, got %d", resp.StatusCode)
	}
}

func get(t *testing.T, target string) *http.Response {
	t.Helper()
	resp, err := http.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func post(t *testing.T, target, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(target, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func patch(t *testing.T, target, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPatch, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decode(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		t.Fatal(err)
	}
}
