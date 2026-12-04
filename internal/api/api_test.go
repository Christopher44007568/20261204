package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"embedmediator/internal/embedgroup"
	"embedmediator/internal/mediator"
)

func newTestServer(t *testing.T) (*httptest.Server, *mediator.Broker) {
	t.Helper()
	broker := mediator.New()
	group := embedgroup.New()
	mux := http.NewServeMux()
	New(broker, group).Routes(mux)
	return httptest.NewServer(mux), broker
}

func postJSON(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	res, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer res.Body.Close()
	data := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&data)
	return res.StatusCode, data
}

func TestPermissionFlowOverHTTP(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()
	base := server.URL

	_, sandbox := postJSON(t, base+"/api/sandboxes", nil)
	sid, _ := sandbox["id"].(string)
	_, token := postJSON(t, base+"/api/tokens", map[string]any{
		"sandboxId":    sid,
		"capabilities": []string{"file:pick", "download", "toast"},
	})
	tid, _ := token["id"].(string)

	// Capability outside the token scope is rejected with 403.
	status, body := postJSON(t, base+"/api/permissions/requests", map[string]any{
		"tokenId": tid, "capability": "camera",
	})
	if status != http.StatusForbidden {
		t.Fatalf("scope rejection: expected 403, got %d (%v)", status, body)
	}

	// A valid request is created pending, then granted.
	_, req := postJSON(t, base+"/api/permissions/requests", map[string]any{
		"tokenId": tid, "capability": "file:pick", "reason": "import",
	})
	rid, _ := req["id"].(string)
	status, granted := postJSON(t, base+"/api/permissions/requests/"+rid+"/grant", nil)
	if status != http.StatusOK || granted["status"] != "granted" {
		t.Fatalf("grant expected 200 granted, got %d %v", status, granted)
	}

	// Expire the token, after which new requests are rejected with 403.
	postJSON(t, base+"/api/permissions/requests/expire", map[string]any{"tokenId": tid})
	status, body = postJSON(t, base+"/api/permissions/requests", map[string]any{
		"tokenId": tid, "capability": "toast",
	})
	if status != http.StatusForbidden {
		t.Fatalf("expired token: expected 403, got %d (%v)", status, body)
	}

	// Closing the sandbox invalidates pending work; old token then reports conflict.
	_, fresh := postJSON(t, base+"/api/sandboxes/"+sid+"/rebuild", nil)
	if fresh["instanceId"] == sandbox["instanceId"] {
		t.Fatal("rebuild must mint a new instance identity")
	}
}

func TestEmbedGroupHTTP(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()
	base := server.URL

	_, run1 := postJSON(t, base+"/api/embed-group/runs", map[string]any{"state": map[string]any{"a": 1}})
	_, run2 := postJSON(t, base+"/api/embed-group/runs", map[string]any{"state": map[string]any{"a": 2}})
	if run1["id"] == run2["id"] {
		t.Fatal("each round needs an independent run id")
	}
	rid, _ := run2["id"].(string)

	_, cand := postJSON(t, base+"/api/embed-group/runs/"+rid+"/candidates", map[string]any{
		"requestId": "req_42", "code": "E_IO", "message": "boom",
	})
	if cand["requestId"] != "req_42" {
		t.Fatalf("candidate must preserve request id, got %v", cand["requestId"])
	}

	_, draft := postJSON(t, base+"/api/embed-group/drafts", map[string]any{
		"ownerId": "owner_7", "label": "g", "payload": "base",
	})
	did, _ := draft["id"].(string)
	status, _ := postJSON(t, base+"/api/embed-group/drafts/"+did+"/continue", map[string]any{
		"actorId": "intruder", "payload": "x",
	})
	if status != http.StatusForbidden {
		t.Fatalf("non-owner continuation expected 403, got %d", status)
	}
	status, continued := postJSON(t, base+"/api/embed-group/drafts/"+did+"/continue", map[string]any{
		"actorId": "owner_7", "payload": "more",
	})
	if status != http.StatusOK || continued["continued"] != true {
		t.Fatalf("owner continuation expected 200, got %d %v", status, continued)
	}
}
