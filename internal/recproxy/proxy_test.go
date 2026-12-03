package recproxy

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProxyRecordsSourceAndReplays(t *testing.T) {
	var (
		gotBody       string
		gotReplayFlag string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		gotBody = buf.String()
		gotReplayFlag = r.Header.Get(ReplayHeader)
		w.Header().Set("X-Upstream", "yes")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	sink, err := OpenJSONLSink(filepath.Join(t.TempDir(), "replay"))
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()

	upstreamURL, _ := url.Parse(upstream.URL)
	proxy := NewProxy(upstreamURL, NewRecorder(sink))
	proxyServer := httptest.NewServer(proxy)
	defer proxyServer.Close()

	req, _ := http.NewRequest(http.MethodPost, proxyServer.URL+"/api/applications/app-1/fields?source=test",
		strings.NewReader(`{"region":"west"}`))
	req.Header.Set("User-Agent", "fundscreen-test-agent")
	req.Header.Set("X-Request-Id", "trace-42")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy status = %d", resp.StatusCode)
	}
	if gotBody != `{"region":"west"}` {
		t.Fatalf("upstream body = %q", gotBody)
	}

	records := proxy.Recorder().List()
	if len(records) != 1 {
		t.Fatalf("expected 1 recorded request, got %d", len(records))
	}
	rec := records[0]
	if rec.Source.UserAgent != "fundscreen-test-agent" || rec.Source.Headers["X-Request-Id"] != "trace-42" {
		t.Fatalf("request source not captured: %+v", rec.Source)
	}
	if rec.UpstreamPath != "/api/applications/app-1/fields" || rec.Query != "source=test" {
		t.Fatalf("path/query not captured: %s ? %s", rec.UpstreamPath, rec.Query)
	}
	if rec.BodyHash == "" || rec.ResponseCode != http.StatusOK {
		t.Fatalf("record missing hash/response: %+v", rec)
	}

	ev, err := proxy.Replay(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ev.ResponseCode != http.StatusOK || ev.Error != "" {
		t.Fatalf("replay failed: %+v", ev)
	}
	if gotReplayFlag != "true" {
		t.Fatalf("replay marker header missing, got %q", gotReplayFlag)
	}
	if len(proxy.Recorder().Replays()) != 1 {
		t.Fatal("replay event not logged")
	}

	data, readErr := readFile(t, sink)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !strings.Contains(data, `"kind":"request"`) || !strings.Contains(data, `"kind":"replay"`) {
		t.Fatalf("JSONL sink missing kinds: %s", data)
	}
}

func TestReplayUnknownRecord(t *testing.T) {
	upstreamURL, _ := url.Parse("http://127.0.0.1:1")
	proxy := NewProxy(upstreamURL, NewRecorder(nil))
	if _, err := proxy.Replay("missing"); err == nil {
		t.Fatal("expected error for unknown record")
	}
}

func TestRecordedTimestampStable(t *testing.T) {
	rec := RecordedRequest{RecordedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)}
	if rec.RecordedAt.IsZero() {
		t.Fatal("zero timestamp")
	}
}

func readFile(t *testing.T, sink *JSONLSink) (string, error) {
	t.Helper()
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if err := sink.w.Flush(); err != nil {
		return "", err
	}
	data, err := os.ReadFile(sink.f.Name())
	return string(data), err
}
