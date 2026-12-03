package gallery

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testAPI struct {
	t       *testing.T
	server  *httptest.Server
	handler *App
}

func newTestAPI(t *testing.T) *testAPI {
	t.Helper()
	handler := New(Options{Seed: false})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &testAPI{t: t, server: server, handler: handler}
}

func (a *testAPI) do(method, path string, body any) (int, map[string]any, http.Header) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, a.server.URL+path, reader)
	if err != nil {
		a.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.server.Client().Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	if len(raw) > 0 && strings.Contains(resp.Header.Get("Content-Type"), "json") {
		_ = json.Unmarshal(raw, &decoded)
	}
	return resp.StatusCode, decoded, resp.Header
}

func (a *testAPI) create(pluginID string, perms, allowed []string) map[string]any {
	a.t.Helper()
	status, body, _ := a.do(http.MethodPost, "/api/instances", map[string]any{
		"pluginId": pluginID, "permissions": perms, "allowedMessages": allowed,
	})
	if status != http.StatusCreated {
		a.t.Fatalf("create %s: status=%d body=%v", pluginID, status, body)
	}
	return body["instance"].(map[string]any)
}

func TestDistinctInstancesAndGates(t *testing.T) {
	api := newTestAPI(t)
	counter := api.create("counter", []string{PermState}, []string{"counter:increment", "counter:changed", "plugin:ready"})
	notes := api.create("notes", []string{PermState}, []string{"note:add", "note:added", "plugin:ready"})

	if counter["id"] == notes["id"] {
		t.Fatal("instances must have distinct identities")
	}
	if counter["identity"] == notes["identity"] {
		t.Fatal("instances must have distinct realm identities")
	}

	status, _, _ := api.do(http.MethodPost, "/api/instances/"+counter["id"].(string)+"/messages", map[string]any{
		"type": "counter:increment", "payload": map[string]any{"by": 1},
	})
	if status != http.StatusAccepted {
		t.Fatalf("allowed message status=%d", status)
	}

	status, body, _ := api.do(http.MethodPost, "/api/instances/"+counter["id"].(string)+"/messages", map[string]any{
		"type": "note:add",
	})
	if status != http.StatusUnprocessableEntity || body["error"].(map[string]any)["code"] != "message_not_declared" {
		t.Fatalf("cross-plugin message should be rejected: status=%d body=%v", status, body)
	}

	status, body, _ = api.do(http.MethodPost, "/api/instances/"+notes["id"].(string)+"/messages", map[string]any{
		"type": "note:copy",
	})
	if status != http.StatusForbidden || body["error"].(map[string]any)["code"] != "message_not_whitelisted" {
		t.Fatalf("non-whitelisted message should be rejected: status=%d body=%v", status, body)
	}
}

func TestPauseRetainsConfigurationAndRejectsMessages(t *testing.T) {
	api := newTestAPI(t)
	instance := api.create("pulse", []string{PermTimer}, []string{"pulse:start", "pulse:tick", "plugin:ready"})
	id := instance["id"].(string)

	status, body, _ := api.do(http.MethodPost, "/api/instances/"+id+"/pause", nil)
	if status != http.StatusOK || body["paused"] != true {
		t.Fatalf("pause status=%d body=%v", status, body)
	}
	paused := body["instance"].(map[string]any)
	if len(paused["permissions"].([]any)) != 1 || len(paused["allowedMessages"].([]any)) != 3 {
		t.Fatalf("pause lost configuration: %v", paused)
	}
	status, body, _ = api.do(http.MethodGet, "/api/instances/"+id, nil)
	if status != http.StatusOK || body["instance"].(map[string]any)["status"] != StatusPaused {
		t.Fatalf("paused config not retained: status=%d body=%v", status, body)
	}
	status, body, _ = api.do(http.MethodPost, "/api/instances/"+id+"/messages", map[string]any{"type": "pulse:start"})
	if status != http.StatusConflict || body["error"].(map[string]any)["code"] != "instance_paused" {
		t.Fatalf("paused message should be rejected: status=%d body=%v", status, body)
	}
	status, _, _ = api.do(http.MethodPost, "/api/instances/"+id+"/messages", map[string]any{"type": "pulse:tick"})
	if status != http.StatusConflict {
		t.Fatalf("paused event should be rejected: status=%d", status)
	}
	status, body, _ = api.do(http.MethodPost, "/api/instances/"+id+"/resume", nil)
	if status != http.StatusOK || body["paused"] != false {
		t.Fatalf("resume status=%d body=%v", status, body)
	}
}

func TestRebuildCreatesNewIdentityAndKeepsConfiguration(t *testing.T) {
	api := newTestAPI(t)
	instance := api.create("counter", []string{PermState, PermTimer}, []string{"counter:increment", "counter:reset", "counter:changed", "plugin:ready"})
	oldID := instance["id"].(string)
	oldIdentity := instance["identity"].(string)

	status, body, _ := api.do(http.MethodPost, "/api/instances/"+oldID+"/rebuild", nil)
	if status != http.StatusOK {
		t.Fatalf("rebuild status=%d body=%v", status, body)
	}
	fresh := body["instance"].(map[string]any)
	if body["sameConfiguration"] != true {
		t.Fatalf("rebuild changed configuration: %v", body)
	}
	if fresh["id"] == oldID || fresh["identity"] == oldIdentity {
		t.Fatalf("rebuild must create a new instance identity: old=%s new=%v", oldID, fresh)
	}
	if fresh["rebuiltFrom"] != oldID {
		t.Fatalf("rebuild lineage missing: %v", fresh)
	}
	if !equalAnySlice(fresh["permissions"], instance["permissions"]) ||
		!equalAnySlice(fresh["allowedMessages"], instance["allowedMessages"]) {
		t.Fatalf("rebuild permissions/allowlist changed: old=%v new=%v", instance, fresh)
	}
	status, _, _ = api.do(http.MethodGet, "/api/instances/"+oldID, nil)
	if status != http.StatusNotFound {
		t.Fatalf("old instance must be fully removed, status=%d", status)
	}
	status, _, _ = api.do(http.MethodPost, "/api/instances/"+oldID+"/messages", map[string]any{"type": "counter:increment"})
	if status != http.StatusNotFound {
		t.Fatalf("old instance must reject messages, status=%d", status)
	}
}

func TestCloseRemovesInstance(t *testing.T) {
	api := newTestAPI(t)
	instance := api.create("theme", []string{PermTheme}, []string{"theme:set", "theme:changed", "plugin:ready"})
	id := instance["id"].(string)
	status, body, _ := api.do(http.MethodDelete, "/api/instances/"+id, nil)
	if status != http.StatusOK || body["closed"] != true {
		t.Fatalf("close status=%d body=%v", status, body)
	}
	status, _, _ = api.do(http.MethodGet, "/api/instances/"+id, nil)
	if status != http.StatusNotFound {
		t.Fatalf("closed instance still registered, status=%d", status)
	}
	if got := len(api.handler.Store().List()); got != 0 {
		t.Fatalf("closed instance still listed: %d", got)
	}
}

func equalAnySlice(a, b any) bool {
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	return string(ra) == string(rb)
}
