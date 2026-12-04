package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newTestProxyServer 组装与 main 相同的路由，并把代理上游指向测试服务器自身。
func newTestProxyServer(t *testing.T) (*httptest.Server, *ProxyHandler, *Recorder) {
	t.Helper()
	rec := NewRecorder()
	mux := http.NewServeMux()
	proxy := NewProxyHandler("", rec)
	proxy.Timeout = 250 * time.Millisecond

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /api/proxy/upstream", HandleUpstream)
	mux.HandleFunc("POST /api/proxy/request", proxy.HandleRequest)
	mux.HandleFunc("POST /api/proxy/replay", proxy.HandleReplay)
	mux.HandleFunc("GET /api/proxy/records", proxy.HandleRecords)

	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	proxy.UpstreamBase = ts.URL + "/api/proxy/upstream"
	return ts, proxy, rec
}

func postJSON(t *testing.T, url string, body any) (*http.Response, ProxyResult) {
	t.Helper()
	buf, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	var result ProxyResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp, result
}

func TestProxySuccessReturnsRedirectAndRecords(t *testing.T) {
	ts, _, rec := newTestProxyServer(t)
	resp, result := postJSON(t, ts.URL+"/api/proxy/request", map[string]string{
		"mode":     "success",
		"location": "https://admin.example.com/admin/proxy-return",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if result.Outcome != modeSuccess || result.Status != http.StatusFound {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Location != "https://admin.example.com/admin/proxy-return" {
		t.Fatalf("location = %q", result.Location)
	}
	if result.RecordID == "" || result.Hash == "" {
		t.Fatalf("record id/hash missing: %+v", result)
	}
	if len(rec.List()) != 1 {
		t.Fatalf("records = %d, want 1", len(rec.List()))
	}
}

func TestProxyTimeoutMode(t *testing.T) {
	ts, _, _ := newTestProxyServer(t)
	resp, result := postJSON(t, ts.URL+"/api/proxy/request", map[string]string{"mode": "timeout"})
	if resp.StatusCode != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", resp.StatusCode)
	}
	if result.Outcome != modeTimeout {
		t.Fatalf("outcome = %q, want timeout; error=%s", result.Outcome, result.Error)
	}
	if !strings.Contains(result.Error, "超时") {
		t.Fatalf("error should mention timeout: %q", result.Error)
	}
}

func TestProxyOfflineMode(t *testing.T) {
	ts, _, _ := newTestProxyServer(t)
	resp, result := postJSON(t, ts.URL+"/api/proxy/request", map[string]string{"mode": "offline"})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}
	if result.Outcome != modeOffline {
		t.Fatalf("outcome = %q, want offline", result.Outcome)
	}
}

func TestReplayReturnsSameCoreResult(t *testing.T) {
	ts, _, _ := newTestProxyServer(t)
	_, original := postJSON(t, ts.URL+"/api/proxy/request", map[string]string{
		"mode":     "success",
		"location": "https://docs.example.com/guide",
	})
	_, replay := postJSON(t, ts.URL+"/api/proxy/replay", map[string]string{"recordId": original.RecordID})
	if !replay.Replayed {
		t.Fatal("replay response must be marked replayed")
	}
	if replay.RecordID != original.RecordID || replay.Hash != original.Hash {
		t.Fatalf("replay identity mismatch: orig %s/%s replay %s/%s",
			original.RecordID, original.Hash, replay.RecordID, replay.Hash)
	}
	if replay.Outcome != original.Outcome || replay.Status != original.Status ||
		replay.Location != original.Location || replay.Body != original.Body ||
		replay.Error != original.Error {
		t.Fatalf("replayed core result differs:\norig=%+v\nreplay=%+v", original, replay)
	}
}

func TestReplayUnknownRecord(t *testing.T) {
	ts, _, _ := newTestProxyServer(t)
	resp, _ := postJSON(t, ts.URL+"/api/proxy/replay", map[string]string{"recordId": "rec-nope"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestProxyRejectsBadMode(t *testing.T) {
	ts, _, _ := newTestProxyServer(t)
	resp, result := postJSON(t, ts.URL+"/api/proxy/request", map[string]string{"mode": "banana"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	if result.Error == "" {
		t.Fatal("expected error message")
	}
}

func TestStaticServedFromWebDir(t *testing.T) {
	// go test 的工作目录是 server/，webDir 应回退到 ../web。
	handler := newMux("http://127.0.0.1:1/api/proxy/upstream", NewRecorder())
	ts := httptest.NewServer(handler)
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d", resp.StatusCode)
	}
	buf := make([]byte, 512)
	n, _ := resp.Body.Read(buf)
	if !strings.Contains(string(buf[:n]), "URL 跳转策略验证器") {
		t.Fatalf("index.html missing title marker: %q", string(buf[:n]))
	}
}
