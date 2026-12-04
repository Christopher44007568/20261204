package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestConcurrentRetriesShareOneInspection(t *testing.T) {
	requestBody, err := json.Marshal(inspectRequest{
		FileName: "retry.svg",
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50"><rect width="20" height="20"/><script>x</script></svg>`,
		Key:      "stable-retry-key",
	})
	if err != nil {
		t.Fatal(err)
	}

	server := &appServer{inflight: make(map[string]*idempotencyEntry)}
	const requests = 12
	var wait sync.WaitGroup
	results := make([]Inspection, requests)
	replays := make([]bool, requests)
	for index := 0; index < requests; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			request := httptest.NewRequest(http.MethodPost, "/api/inspect", bytes.NewReader(requestBody))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			server.handleInspect(response, request)
			if response.Code != http.StatusOK {
				t.Errorf("request %d returned %d: %s", index, response.Code, response.Body.String())
				return
			}
			if err := json.Unmarshal(response.Body.Bytes(), &results[index]); err != nil {
				t.Errorf("request %d decode: %v", index, err)
			}
			replays[index] = response.Header().Get("Idempotent-Replay") == "true"
		}(index)
	}
	wait.Wait()

	first := results[0]
	if !first.Confirmed {
		t.Fatalf("inspection was not confirmed: %s", first.Error)
	}
	replayCount := 0
	for index, result := range results {
		if result.RequestID != first.RequestID || result.SanitizedSHA256 != first.SanitizedSHA256 {
			t.Fatalf("request %d did not share the idempotent result", index)
		}
		if len(result.Findings) != len(first.Findings) || len(first.Findings) != 1 {
			t.Fatalf("retry duplicated or dropped findings: request %d has %d, first has %d", index, len(result.Findings), len(first.Findings))
		}
		if replays[index] {
			replayCount++
		}
	}
	if replayCount < requests-1 {
		t.Fatalf("expected at least %d replay responses, got %d", requests-1, replayCount)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/inspect", bytes.NewReader(requestBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.handleInspect(response, request)
	if response.Header().Get("Idempotent-Replay") != "true" {
		t.Fatal("completed retry was not marked as a replay")
	}
}

func TestInspectRejectsUnsupportedMediaType(t *testing.T) {
	server := &appServer{inflight: make(map[string]*idempotencyEntry)}
	request := httptest.NewRequest(http.MethodPost, "/api/inspect", bytes.NewBufferString("<svg/>"))
	request.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	server.handleInspect(response, request)
	if response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d", response.Code)
	}
}
