package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(New().Handler())
}

func getJSON(t *testing.T, url string, target any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET %s status %d: %s", url, resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("GET %s content-type = %q", url, ct)
	}
	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
}

func TestHealthEndpoint(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	var info map[string]any
	getJSON(t, ts.URL+"/api/protocol/health", &info)
	if info["name"] != "ipb-bench-data" {
		t.Fatalf("unexpected health: %v", info)
	}
	if info["decisionInFrontend"] != true {
		t.Fatal("health must state decisions stay in frontend")
	}
}

func TestSamplesEndpoint(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	var body struct {
		Count   int `json:"count"`
		Samples []struct {
			ID        string         `json:"id"`
			Direction string         `json:"direction"`
			Payload   map[string]any `json:"payload"`
		} `json:"samples"`
	}
	getJSON(t, ts.URL+"/api/protocol/samples", &body)
	if body.Count != len(body.Samples) || body.Count < 6 {
		t.Fatalf("count=%d len=%d", body.Count, len(body.Samples))
	}
}

func TestTimeoutRecordsEndpoint(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	var body struct {
		Count   int `json:"count"`
		Records []struct {
			RequestID string `json:"requestId"`
			Outcome   string `json:"outcome"`
		} `json:"records"`
	}
	getJSON(t, ts.URL+"/api/protocol/timeout-records", &body)
	if body.Count != len(body.Records) || body.Count < 3 {
		t.Fatalf("count=%d len=%d", body.Count, len(body.Records))
	}
	for _, r := range body.Records {
		if r.Outcome != "timeout" || r.RequestID == "" {
			t.Fatalf("bad record: %+v", r)
		}
	}
}

func TestEmbeddedUIAssets(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	for _, path := range []string{"/", "/styles.css", "/js/app/app.mjs", "/js/core/guard.mjs", "/plugin/bench-plugin.html"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s status %d body %.200s", path, resp.StatusCode, body)
			continue
		}
		if len(body) == 0 {
			t.Errorf("GET %s returned empty body", path)
		}
	}
}
