package gallery

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFaultAlternativesAreIsolatedAndRecovered(t *testing.T) {
	api := newTestAPI(t)
	chaos := api.create("chaos", []string{PermDemo}, []string{"chaos:throw", "chaos:state", "plugin:ready"})
	healthy := api.create("counter", []string{PermState}, []string{"counter:increment", "counter:changed", "plugin:ready"})
	chaosID := chaos["id"].(string)
	healthyID := healthy["id"].(string)

	cases := []struct {
		mode string
		want int
	}{
		{"http_503", http.StatusServiceUnavailable},
		{"conflict_409", http.StatusConflict},
		{"not_found_404", http.StatusNotFound},
		{"panic_500", http.StatusInternalServerError},
		{"empty_204", http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			status, body, header := api.do(http.MethodPost, "/api/instances/"+chaosID+"/fault", map[string]any{"mode": tc.mode})
			if status != tc.want {
				t.Fatalf("mode=%s status=%d body=%v", tc.mode, status, body)
			}
			if requestID := header.Get("X-Request-ID"); !strings.HasPrefix(requestID, "req_") {
				t.Fatalf("missing request evidence header: %q", requestID)
			}
			if tc.mode == "panic_500" && body["error"].(map[string]any)["code"] != "panic_recovered" {
				t.Fatalf("panic was not converted to structured evidence: %v", body)
			}
		})
	}

	status, body, _ := api.do(http.MethodPost, "/api/instances/"+healthyID+"/messages", map[string]any{"type": "counter:increment"})
	if status != http.StatusAccepted {
		t.Fatalf("neighbouring instance was affected by chaos faults: status=%d body=%v", status, body)
	}
	status, body, _ = api.do(http.MethodPost, "/api/instances/"+chaosID+"/events", map[string]any{"type": "chaos:state"})
	if status != http.StatusAccepted {
		t.Fatalf("chaos instance did not survive panic: status=%d body=%v", status, body)
	}

	status, body, _ = api.do(http.MethodGet, "/api/evidence?instanceId="+chaosID+"&limit=100", nil)
	if status != http.StatusOK {
		t.Fatalf("evidence status=%d", status)
	}
	evidence := body["evidence"].([]any)
	seenFault := false
	for _, raw := range evidence {
		item := raw.(map[string]any)
		if item["kind"] == "fault" && item["fault"] == "panic_500" {
			seenFault = true
		}
	}
	if !seenFault {
		t.Fatalf("fault evidence missing: %v", evidence)
	}
}

func TestMalformedFaultBodyIsIntentional(t *testing.T) {
	api := newTestAPI(t)
	instance := api.create("chaos", []string{PermDemo}, []string{"chaos:throw", "plugin:ready"})
	id := instance["id"].(string)
	req, _ := http.NewRequest(http.MethodPost, api.server.URL+"/api/instances/"+id+"/fault", strings.NewReader(`{"mode":"malformed_json"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := api.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("malformed fault status=%d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Gallery-Fault"); got != "malformed_json" {
		t.Fatalf("fault header=%q", got)
	}
	raw, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(raw), `"proof":`) || !strings.HasSuffix(string(raw), `"proof":`) {
		t.Fatalf("expected intentionally truncated JSON, got %q", raw)
	}
}

func TestIgnoredReplyEvidenceSurvivesClosedInstance(t *testing.T) {
	api := newTestAPI(t)
	instance := api.create("counter", []string{PermState}, []string{"counter:increment", "plugin:ready"})
	id := instance["id"].(string)
	if status, _, _ := api.do(http.MethodPost, "/api/instances/"+id+"/close", nil); status != http.StatusOK {
		t.Fatalf("close status=%d", status)
	}
	status, body, _ := api.do(http.MethodPost, "/api/evidence/ignored", map[string]any{
		"instanceId": id, "requestId": "req_late", "reason": "reply arrived after iframe disposal",
	})
	if status != http.StatusAccepted || body["ignored"] != true {
		t.Fatalf("ignored evidence status=%d body=%v", status, body)
	}
	status, body, _ = api.do(http.MethodGet, "/api/evidence?instanceId="+id+"&limit=20", nil)
	if status != http.StatusOK {
		t.Fatalf("evidence status=%d", status)
	}
	if len(body["evidence"].([]any)) == 0 {
		t.Fatal("stale reply evidence should remain auditable after close")
	}
}

func TestDelayedFaultStillRepliesAfterInstanceClose(t *testing.T) {
	api := newTestAPI(t)
	instance := api.create("counter", []string{PermState}, []string{"counter:increment", "plugin:ready"})
	id := instance["id"].(string)
	finished := make(chan int, 1)
	go func() {
		req, err := http.NewRequest(http.MethodPost, api.server.URL+"/api/instances/"+id+"/fault", strings.NewReader(`{"mode":"delay_ok","delayMs":300}`))
		if err != nil {
			finished <- -1
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := api.server.Client().Do(req)
		if err != nil {
			finished <- -1
			return
		}
		defer resp.Body.Close()
		finished <- resp.StatusCode
	}()
	time.Sleep(70 * time.Millisecond)
	status, body, _ := api.do(http.MethodPost, "/api/instances/"+id+"/close", nil)
	if status != http.StatusOK || body["closed"] != true {
		t.Fatalf("close status=%d body=%v", status, body)
	}
	select {
	case code := <-finished:
		if code != http.StatusOK {
			t.Fatalf("delayed handler should still reply 200 after close, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("delayed fault handler did not finish")
	}
	status, _, _ = api.do(http.MethodGet, "/api/instances/"+id, nil)
	if status != http.StatusNotFound {
		t.Fatalf("old instance must remain removed, status=%d", status)
	}
	status, body, _ = api.do(http.MethodGet, "/api/evidence?instanceId="+id+"&limit=20", nil)
	if status != http.StatusOK {
		t.Fatalf("evidence status=%d", status)
	}
	found := false
	for _, raw := range body["evidence"].([]any) {
		item := raw.(map[string]any)
		if item["kind"] == "fault" && item["fault"] == "delay_ok" {
			found = true
		}
	}
	if !found {
		t.Fatalf("delayed fault evidence missing after close: %v", body["evidence"])
	}
}
