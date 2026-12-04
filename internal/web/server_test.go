package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"offline-reader/internal/pack"
	"offline-reader/internal/responsesvc"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	p, err := pack.Load(filepath.Join("..", "..", "pack"))
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	svc := responsesvc.New()
	svc.SetLateDelay(0)
	hostFS := os.DirFS(filepath.Join("..", "..", "web"))
	srv := New(p, svc, hostFS)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func get(t *testing.T, ts *httptest.Server, path string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(body)
}

func postJSON(t *testing.T, ts *httptest.Server, path string, payload string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(ts.URL+path, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var m map[string]any
	_ = json.Unmarshal(body, &m)
	return resp.StatusCode, m
}

func TestHostShellAndAssets(t *testing.T) {
	_, ts := newTestServer(t)
	resp, body := get(t, ts, "/")
	if resp.StatusCode != 200 || !strings.Contains(body, "readerFrame") || !strings.Contains(body, "host.js") {
		t.Fatalf("host shell wrong: status=%d len=%d", resp.StatusCode, len(body))
	}
	if ct := resp.Header.Get("Content-Security-Policy"); !strings.Contains(ct, "script-src 'self'") {
		t.Fatalf("host CSP missing: %q", ct)
	}
	resp, body = get(t, ts, "/__host/host-core.mjs")
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("mjs must serve as JS module: status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(body, "createResultCoordinator") {
		t.Fatal("host-core.mjs content missing")
	}
	_, bridge := get(t, ts, "/__host/bridge.js")
	if !strings.Contains(bridge, "reader:restore-scroll") {
		t.Fatal("bridge content missing")
	}
}

func TestManifestAndHealth(t *testing.T) {
	_, ts := newTestServer(t)
	resp, body := get(t, ts, "/__api/health")
	if resp.StatusCode != 200 || !strings.Contains(body, `"ok": true`) {
		t.Fatalf("health wrong: %d %s", resp.StatusCode, body)
	}
	_, body = get(t, ts, "/__api/manifest")
	var m pack.PublicManifest
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Pages) != 6 || m.StartPage != "home" {
		t.Fatalf("manifest pages=%d start=%s", len(m.Pages), m.StartPage)
	}
}

func TestPackPageGatewayInjectionAndCSP(t *testing.T) {
	_, ts := newTestServer(t)
	resp, body := get(t, ts, "/__pack/page/home")
	if resp.StatusCode != 200 {
		t.Fatalf("page status=%d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `<base href="/__pack/m/pages/">`) {
		t.Fatal("missing injected base")
	}
	if !strings.Contains(body, `/__host/bridge.js`) {
		t.Fatal("missing bridge injection")
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, want := range []string{"connect-src 'none'", "script-src 'self'", "frame-ancestors 'self'"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP %q missing %q", csp, want)
		}
	}
	if resp.Header.Get("X-Mapped-Logical") != "pages/home.html" {
		t.Fatalf("X-Mapped-Logical=%q", resp.Header.Get("X-Mapped-Logical"))
	}
}

func TestMappedAssetUsesRenamedTarget(t *testing.T) {
	_, ts := newTestServer(t)
	resp, body := get(t, ts, "/__pack/m/assets/reader.css")
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("css status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(body, "--accent") || !strings.Contains(body, ".lab-log") {
		t.Fatal("served css should be reader.v1.css content (pack stylesheet)")
	}
}

func TestUnmappedResourceBlockedAndAudited(t *testing.T) {
	srv, ts := newTestServer(t)
	resp, body := get(t, ts, "/__pack/m/secret/outside.txt")
	if resp.StatusCode != 404 || !strings.Contains(body, "unmapped_resource") {
		t.Fatalf("unmapped should 404 structured: %d %s", resp.StatusCode, body)
	}
	events := srv.Service.Audit()
	found := false
	for _, e := range events {
		if e.Kind == "mapping-deny" && strings.Contains(e.Target, "secret/outside.txt") {
			found = true
		}
	}
	if !found {
		t.Fatal("denial must be recorded in audit")
	}
}

func TestMissingFixtureStays404(t *testing.T) {
	_, ts := newTestServer(t)
	resp, body := get(t, ts, "/__pack/page/missing")
	if resp.StatusCode != 404 || !strings.Contains(body, "mapped_target_missing") {
		t.Fatalf("missing fixture should be mapped_target_missing: %d %s", resp.StatusCode, body)
	}
	_, local := get(t, ts, "/__api/reading/local?page=missing")
	if !strings.Contains(local, `"status": "missing"`) {
		t.Fatalf("local verdict should be missing: %s", local)
	}
}

func TestFaultInjectionConsumedThenHealthy(t *testing.T) {
	_, ts := newTestServer(t)
	code, m := postJSON(t, ts, "/__api/fault/arm", `{"rules":[{"target":"page:quickstart","status":503,"reason":"repeatable failure","times":1}]}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("arm failed: %d %v", code, m)
	}
	resp, body := get(t, ts, "/__pack/page/quickstart")
	if resp.StatusCode != 503 || resp.Header.Get("X-Fault-Injected") != "1" || !strings.Contains(body, "repeatable failure") {
		t.Fatalf("injected failure wrong: %d %s headers=%v", resp.StatusCode, body, resp.Header)
	}
	if resp2, _ := get(t, ts, "/__pack/page/quickstart"); resp2.StatusCode != 200 {
		t.Fatalf("one-shot consumed, second call should be 200, got %d", resp2.StatusCode)
	}
	postJSON(t, ts, "/__api/fault/reset", `{}`)
}

func TestLateMismatchDemoFlow(t *testing.T) {
	_, ts := newTestServer(t)
	code, m := postJSON(t, ts, "/__api/fault/demo-late-mismatch", `{"page":"late","delayMs":1}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("demo arm failed: %d %v", code, m)
	}
	_, body := get(t, ts, "/__api/reading/late?page=late")
	var v responsesvc.Verdict
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	if v.Status != "unavailable" || !v.Injected || !strings.Contains(v.Reason, "不一致") {
		t.Fatalf("late mismatch verdict wrong: %+v", v)
	}
	// One-shot consumed: healthy again.
	_, body2 := get(t, ts, "/__api/reading/late?page=late")
	var v2 responsesvc.Verdict
	_ = json.Unmarshal([]byte(body2), &v2)
	if v2.Status != "available" || v2.Injected {
		t.Fatalf("second late should be healthy: %+v", v2)
	}
}

func TestUnknownAPIRouteAndUnknownPage(t *testing.T) {
	_, ts := newTestServer(t)
	if resp, _ := get(t, ts, "/__api/nope"); resp.StatusCode != 404 {
		t.Fatalf("unknown api=%d", resp.StatusCode)
	}
	if resp, _ := get(t, ts, "/__pack/page/nope"); resp.StatusCode != 404 {
		t.Fatalf("unknown page=%d", resp.StatusCode)
	}
}

func TestHostDoesNotProxyExternalURL(t *testing.T) {
	_, ts := newTestServer(t)
	resp, _ := get(t, ts, "/__pack/m/https://example.com/resource")
	if resp.StatusCode != 404 {
		t.Fatalf("external-looking logical key must be unmapped 404, got %d", resp.StatusCode)
	}
}
