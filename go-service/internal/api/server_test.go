package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"erg-service/internal/version"
)

func newTestServer() (*httptest.Server, *version.Store, *time.Time) {
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return base }
	store := version.NewStore(clock)
	server := httptest.NewServer(NewServer(store, "").Handler())
	return server, store, &base
}

func decode[T any](t *testing.T, body *bytes.Buffer) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(body.Bytes(), &out); err != nil {
		t.Fatalf("decode failed: %v body=%s", err, body.String())
	}
	return out
}

func TestSampleReturnsControlledItems(t *testing.T) {
	server, _, _ := newTestServer()
	defer server.Close()

	resp, err := http.Get(server.URL + "/api/sample")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var body bytes.Buffer
	_, _ = body.ReadFrom(resp.Body)
	payload := decode[SampleResponse](t, &body)
	if payload.Status != "ok" || payload.Count != 3 {
		t.Fatalf("unexpected payload: %+v", payload)
	}
}

func TestSampleDistinguishesZeroResultsFromFailure(t *testing.T) {
	server, _, _ := newTestServer()
	defer server.Close()

	// 零结果：HTTP 200 + status=empty
	emptyResp, err := http.Get(server.URL + "/api/sample?empty=1")
	if err != nil {
		t.Fatal(err)
	}
	var emptyBody bytes.Buffer
	_, _ = emptyBody.ReadFrom(emptyResp.Body)
	emptyResp.Body.Close()
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("zero-result request should succeed, got %d", emptyResp.StatusCode)
	}
	emptyPayload := decode[SampleResponse](t, &emptyBody)
	if emptyPayload.Status != "empty" || emptyPayload.Count != 0 {
		t.Fatalf("expected empty/0, got %+v", emptyPayload)
	}

	// 请求失败：HTTP 502 + status=error
	failResp, err := http.Get(server.URL + "/api/sample?fail=1")
	if err != nil {
		t.Fatal(err)
	}
	var failBody bytes.Buffer
	_, _ = failBody.ReadFrom(failResp.Body)
	failResp.Body.Close()
	if failResp.StatusCode != http.StatusBadGateway {
		t.Fatalf("failure should be 502, got %d", failResp.StatusCode)
	}
	failPayload := decode[SampleResponse](t, &failBody)
	if failPayload.Status != "error" || failPayload.Message == "" {
		t.Fatalf("expected error with message, got %+v", failPayload)
	}
}

func TestExternalResourceControlledFailure(t *testing.T) {
	server, _, _ := newTestServer()
	defer server.Close()

	okResp, err := http.Get(server.URL +
		"/api/external-resource?url=https://img.example.com/a.png")
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", okResp.StatusCode)
	}

	failResp, err := http.Get(server.URL +
		"/api/external-resource?url=https://img.example.com/a.png&fail=1")
	if err != nil {
		t.Fatal(err)
	}
	failResp.Body.Close()
	if failResp.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 for controlled failure, got %d", failResp.StatusCode)
	}
}

func TestRollbackEndpointKeepsNewerData(t *testing.T) {
	server, _, now := newTestServer()
	defer server.Close()

	post := func(path string, body string) {
		req, _ := http.NewRequest(http.MethodPost, server.URL+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode >= 300 {
			t.Fatalf("POST %s failed: %d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}

	post("/api/version/records", `{"key":"title","value":"old"}`)
	post("/api/version/checkpoints", `{"id":"cp1","note":"before"}`)
	*now = now.Add(time.Minute)
	post("/api/version/records", `{"key":"title","value":"new"}`)

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/version/rollback/cp1", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rollback failed: %d", resp.StatusCode)
	}
	var body bytes.Buffer
	_, _ = body.ReadFrom(resp.Body)

	var payload struct {
		Status  string           `json:"status"`
		Records []version.Record `json:"records"`
	}
	if err := json.Unmarshal(body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Records) != 1 || payload.Records[0].Value != "new" {
		t.Fatalf("newer record must survive rollback, got %+v", payload.Records)
	}
}

func TestHealth(t *testing.T) {
	server, _, _ := newTestServer()
	defer server.Close()
	resp, err := http.Get(server.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health check failed: %d", resp.StatusCode)
	}
}
