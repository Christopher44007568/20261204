package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"museoloan/loan"
)

func newTestServer(t *testing.T) (*httptest.Server, *Client) {
	t.Helper()
	handler := NewServer(loan.NewService()).Handler()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	retry := RetryConfig{MaxAttempts: 4, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	return server, NewClient(server.URL, retry)
}

func TestEndToEnd_CreateAddRemoveAndVersionedPayload(t *testing.T) {
	_, client := newTestServer(t)
	ctx := context.Background()

	exhibits := []ExhibitInput{{
		ID: "e1", Title: "Mona study", Category: "painting", Transports: []string{"land"},
	}}
	created, err := client.CreateApplication(ctx, "app-1", exhibits)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var app loan.Application
	if err := json.Unmarshal(created, &app); err != nil {
		t.Fatal(err)
	}
	if app.Version != 0 {
		t.Fatalf("unexpected version %d", app.Version)
	}

	added, err := client.AddExhibit(ctx, "app-1", 0, ExhibitInput{
		ID: "e2", Title: "Vase", Category: "ceramic", Transports: []string{"land"},
	})
	if err != nil {
		t.Fatalf("add exhibit: %v", err)
	}
	_ = json.Unmarshal(added, &app)
	if app.Version != 1 || len(app.Materials) == 0 {
		t.Fatalf("add should produce version 1 with materials, got v%d mats=%d",
			app.Version, len(app.Materials))
	}

	// Shared vs exclusive material flags in the versioned payload.
	payloadRaw, err := client.GetPayload(ctx, "app-1", 1)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	var payload loan.Payload
	if err := json.Unmarshal(payloadRaw, &payload); err != nil {
		t.Fatal(err)
	}
	sharedCount := 0
	for _, mat := range payload.Materials {
		if mat.Shared {
			sharedCount++
		}
	}
	if sharedCount == 0 {
		t.Fatal("expected at least one shared material in multi-exhibit payload")
	}

	// Remove e1 using the current version; its exclusive materials disappear.
	removed, err := client.RemoveExhibit(ctx, "app-1", 1, "e1")
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	_ = json.Unmarshal(removed, &app)
	if app.Version != 2 {
		t.Fatalf("remove should advance to version 2, got %d", app.Version)
	}
	for _, mat := range app.Materials {
		if mat.Code == "mat_painting_condition" {
			t.Fatal("exclusive painting material must be removed over HTTP")
		}
	}

	// A stale version request is a 409 conflict and is not retried.
	if _, err := client.RemoveExhibit(ctx, "app-1", 1, "e2"); err == nil {
		t.Fatal("expected conflict error")
	} else {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
			t.Fatalf("expected 409 APIError, got %v", err)
		}
	}
}

func TestEndToEnd_DraftStageCancelCommit(t *testing.T) {
	_, client := newTestServer(t)
	ctx := context.Background()

	_, err := client.CreateApplication(ctx, "app-9", []ExhibitInput{{
		ID: "e1", Title: "Tapestry", Category: "textile", Transports: []string{"land"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.StageTransport(ctx, "app-9", 0, "e1", "air"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := client.CancelDraft(ctx, "app-9"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	raw, _ := client.GetPayload(ctx, "app-9", 0)
	var payload loan.Payload
	json.Unmarshal(raw, &payload)
	for _, mat := range payload.Materials {
		if mat.Code == "mat_air_iat" {
			t.Fatal("cancelled draft must not surface air requirements")
		}
	}

	if _, err := client.StageTransport(ctx, "app-9", 0, "e1", "sea"); err != nil {
		t.Fatalf("re-stage: %v", err)
	}
	if _, err := client.CommitDraft(ctx, "app-9", "draft-key-1"); err != nil {
		t.Fatalf("commit draft: %v", err)
	}
	raw, _ = client.GetPayload(ctx, "app-9", 1)
	json.Unmarshal(raw, &payload)
	foundSea := false
	for _, mat := range payload.Materials {
		if mat.Code == "mat_sea_climate" {
			foundSea = true
		}
	}
	if !foundSea {
		t.Fatal("committed draft must add sea freight requirements")
	}

	// Idempotent commit replay does not advance the version again.
	if _, err := client.CommitDraft(ctx, "app-9", "draft-key-1"); err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	raw, _ = client.GetPayload(ctx, "app-9", 1)
	json.Unmarshal(raw, &payload)
	if payload.Version != 1 {
		t.Fatalf("idempotent replay must not create another version, got %d", payload.Version)
	}
}

// The client retries transient 502 responses and then succeeds locally.
func TestClient_RetriesTransientFailures(t *testing.T) {
	var failures int32
	flaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/applications" && atomic.AddInt32(&failures, 1) <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"temporary outage","code":"internal"}`))
			return
		}
		NewServer(loan.NewService()).Handler().ServeHTTP(w, r)
	}))
	defer flaky.Close()

	retry := RetryConfig{MaxAttempts: 4, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	client := NewClient(flaky.URL, retry)
	_, err := client.CreateApplication(context.Background(), "app-retry", []ExhibitInput{{
		ID: "e1", Title: "Bust", Category: "sculpture", Transports: []string{"courier_hand_carry"},
	}})
	if err != nil {
		t.Fatalf("request should succeed after retries: %v", err)
	}
	if got := atomic.LoadInt32(&failures); got != 3 {
		t.Fatalf("expected 3 attempts (2 failures + success), got %d", got)
	}
}

// 4xx responses are not retried.
func TestClient_DoesNotRetryClientErrors(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad","code":"validation"}`))
	}))
	defer server.Close()

	retry := RetryConfig{MaxAttempts: 4, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	client := NewClient(server.URL, retry)
	_, err := client.GetPayload(context.Background(), "x", 0)
	if err == nil {
		t.Fatal("expected error")
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("client error must be attempted once, got %d", calls)
	}
}
