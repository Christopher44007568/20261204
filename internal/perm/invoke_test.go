package perm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestAPI(t *testing.T) (*API, *httptest.Server) {
	t.Helper()
	st := NewStore()
	a := NewAPI(st)
	a.Gateway.Timeout = 50 * time.Millisecond
	a.Gateway.OpDelay = 200 * time.Millisecond
	srv := httptest.NewServer(a.Handler(nil))
	t.Cleanup(srv.Close)
	return a, srv
}

func postInvoke(t *testing.T, srv *httptest.Server, pid, cap string, body string) (int, InvokeResponse) {
	t.Helper()
	res, err := http.Post(srv.URL+"/api/plugins/"+pid+"/capabilities/"+cap+"/invoke",
		"application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("post invoke: %v", err)
	}
	defer res.Body.Close()
	var resp InvokeResponse
	if err := json.NewDecoder(res.Body).Decode(&resp); err != nil {
		t.Fatalf("decode invoke response: %v", err)
	}
	return res.StatusCode, resp
}

func TestGatewayTimeoutOnceReplaysAndSucceeds(t *testing.T) {
	a, _ := newTestAPI(t)
	resp := a.Gateway.Invoke(context.Background(), "exporter", CapDownload, InvokeRequest{Fault: "timeout_once"})
	if !resp.OK {
		t.Fatalf("expected recovered success, error=%+v", resp.Error)
	}
	if resp.Attempts != 2 || !resp.Replayed {
		t.Fatalf("expected exactly 2 attempts with replay, got attempts=%d replayed=%v", resp.Attempts, resp.Replayed)
	}
	if resp.Source != SourceExplicit || resp.Effective != DecisionAllow {
		t.Fatalf("unexpected authority: source=%s effective=%s", resp.Source, resp.Effective)
	}
	if resp.Result == nil {
		t.Fatal("expected capability result after replay")
	}
	if resp.DurationMS < 40 {
		t.Fatalf("expected at least one timeout window elapsed, got %dms", resp.DurationMS)
	}
}

func TestHTTPTimeoutAlwaysReturnsReason(t *testing.T) {
	_, srv := newTestAPI(t)
	status, resp := postInvoke(t, srv, "exporter", "download", `{"fault":"timeout_always"}`)
	if status != http.StatusGatewayTimeout {
		t.Fatalf("expected 504, got %d body=%+v", status, resp.Error)
	}
	if resp.Error == nil || resp.Error.Code != "capability_timeout" {
		t.Fatalf("expected capability_timeout error, got %+v", resp.Error)
	}
	if resp.Error.Attempts != 2 || resp.Error.ReplayPolicy != ReplayPolicyName {
		t.Fatalf("replay accounting wrong: %+v", resp.Error)
	}
	if !strings.Contains(resp.Error.Reason, "重放") || resp.Error.LastError == "" {
		t.Fatalf("reason must explain replay and last error: %+v", resp.Error)
	}
}

func TestHTTPCapabilityErrorDoesNotReplay(t *testing.T) {
	_, srv := newTestAPI(t)
	status, resp := postInvoke(t, srv, "exporter", "download", `{"fault":"error"}`)
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if resp.Error == nil || resp.Error.Code != "capability_error" {
		t.Fatalf("expected capability_error, got %+v", resp.Error)
	}
	if resp.Error.Attempts != 1 {
		t.Fatalf("non-timeout error must not be replayed, attempts=%d", resp.Error.Attempts)
	}
}

func TestInvokeDeniedAfterRevoke(t *testing.T) {
	a, srv := newTestAPI(t)
	// Revoke an inherited grant through the API surface first.
	rev, err := http.Post(srv.URL+"/api/plugins/notes/permissions/storage/revoke", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	rev.Body.Close()
	if rev.StatusCode != 200 {
		t.Fatalf("revoke status %d", rev.StatusCode)
	}

	status, resp := postInvoke(t, srv, "notes", "storage", `{"fault":"ok"}`)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 after revoke, got %d", status)
	}
	if resp.Error == nil || resp.Error.Code != "permission_denied" {
		t.Fatalf("expected permission_denied, got %+v", resp.Error)
	}
	if resp.Error.Source != SourceExplicit {
		t.Fatalf("denial reason should cite explicit revocation source, got %s", resp.Error.Source)
	}

	// The terminal failure is enqueued as a relocatable incident.
	items := a.Store.ListReviews(string(ReviewOpen))
	var found bool
	for _, it := range items {
		if it.Kind == ReviewRuntimeIncident && it.PluginID == "notes" && it.Capability == CapStorage {
			found = true
			if it.Locator != "#/matrix/notes/storage" {
				t.Fatalf("incident locator wrong: %s", it.Locator)
			}
		}
	}
	if !found {
		t.Fatal("expected runtime incident review item for denied invoke")
	}
}

func TestInvokeUndeclared(t *testing.T) {
	_, srv := newTestAPI(t)
	status, resp := postInvoke(t, srv, "notes", "clipboard", `{}`)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", status)
	}
	if resp.Error == nil || resp.Error.Code != "undeclared_capability" {
		t.Fatalf("expected undeclared_capability, got %+v", resp.Error)
	}
	if !strings.Contains(resp.Error.Reason, "未声明") {
		t.Fatalf("reason should mention undeclared: %s", resp.Error.Reason)
	}
}

func TestInvokeStorageAndDownloadSideEffects(t *testing.T) {
	_, srv := newTestAPI(t)
	status, resp := postInvoke(t, srv, "notes", "storage", `{"payload":{"action":"set","key":"k","value":"v1"}}`)
	if status != 200 || !resp.OK || resp.Result == nil {
		t.Fatalf("storage set failed: status=%d resp=%+v", status, resp)
	}
	status, resp = postInvoke(t, srv, "notes", "storage", `{"payload":{"action":"get","key":"k"}}`)
	if status != 200 || !resp.OK {
		t.Fatalf("storage get failed: %+v", resp.Error)
	}
	if m, _ := resp.Result.(map[string]any); m["value"] != "v1" {
		t.Fatalf("storage round trip mismatch: %+v", resp.Result)
	}

	status, resp = postInvoke(t, srv, "exporter", "download", `{"payload":{"filename":"t.txt","content":"hello"}}`)
	if status != 200 || !resp.OK {
		t.Fatalf("download invoke failed: %+v", resp.Error)
	}
	m, _ := resp.Result.(map[string]any)
	url, _ := m["downloadUrl"].(string)
	if url == "" {
		t.Fatalf("missing downloadUrl: %+v", m)
	}
	dl, err := http.Get(srv.URL + url)
	if err != nil {
		t.Fatal(err)
	}
	defer dl.Body.Close()
	if dl.StatusCode != 200 || !strings.Contains(dl.Header.Get("Content-Disposition"), "t.txt") {
		t.Fatalf("download endpoint wrong: status=%d disp=%s", dl.StatusCode, dl.Header.Get("Content-Disposition"))
	}
}

func TestMatrixAndLocateHTTPEndpoints(t *testing.T) {
	_, srv := newTestAPI(t)
	res, err := http.Get(srv.URL + "/api/matrix")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var matrix MatrixResponse
	if err := json.NewDecoder(res.Body).Decode(&matrix); err != nil {
		t.Fatal(err)
	}
	if len(matrix.Cells) != 20 {
		t.Fatalf("expected 20 cells, got %d", len(matrix.Cells))
	}

	res, err = http.Get(srv.URL + "/api/locate?pluginId=notes&capability=storage")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var loc map[string]any
	_ = json.NewDecoder(res.Body).Decode(&loc)
	if loc["hash"] != "#/matrix/notes/storage" {
		t.Fatalf("locate hash wrong: %v", loc["hash"])
	}

	res, err = http.Get(srv.URL + "/api/review-items?status=open")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var reviews map[string]any
	_ = json.NewDecoder(res.Body).Decode(&reviews)
	items, _ := reviews["items"].([]any)
	if len(items) != 5 {
		t.Fatalf("expected 5 open seed reviews, got %d", len(items))
	}

	// status=all must return every item (used by the console queue tab).
	resAll, err := http.Get(srv.URL + "/api/review-items?status=all")
	if err != nil {
		t.Fatal(err)
	}
	defer resAll.Body.Close()
	if resAll.StatusCode != 200 {
		t.Fatalf("status=all should be accepted, got %d", resAll.StatusCode)
	}
	var allReviews map[string]any
	_ = json.NewDecoder(resAll.Body).Decode(&allReviews)
	allItems, _ := allReviews["items"].([]any)
	if len(allItems) < 5 {
		t.Fatalf("status=all expected at least 5 items, got %d", len(allItems))
	}
}

func TestHTTPExportImportRoundTrip(t *testing.T) {
	_, srv := newTestAPI(t)
	// Mutate via HTTP.
	put, err := http.NewRequest(http.MethodPut, srv.URL+"/api/plugins/chat-widget/permissions/message",
		strings.NewReader(`{"decision":"deny"}`))
	if err != nil {
		t.Fatal(err)
	}
	put.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(put)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("put permission status %d", res.StatusCode)
	}

	exp, err := http.Get(srv.URL + "/api/config/export")
	if err != nil {
		t.Fatal(err)
	}
	var bundle ExportBundle
	if err := json.NewDecoder(exp.Body).Decode(&bundle); err != nil {
		t.Fatal(err)
	}
	exp.Body.Close()
	if bundle.Format != ExportFormat {
		t.Fatalf("bad export format %q", bundle.Format)
	}

	imp, err := http.Post(srv.URL+"/api/config/import", "application/json",
		strings.NewReader(mustMarshal(bundle)))
	if err != nil {
		t.Fatal(err)
	}
	defer imp.Body.Close()
	if imp.StatusCode != 200 {
		t.Fatalf("import status %d", imp.StatusCode)
	}
	var reportResp struct {
		Report ImportReport `json:"report"`
	}
	if err := json.NewDecoder(imp.Body).Decode(&reportResp); err != nil {
		t.Fatal(err)
	}
	if reportResp.Report.OverridesSaved < 3 {
		t.Fatalf("expected overrides restored, report=%+v", reportResp.Report)
	}
}

func mustMarshal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
