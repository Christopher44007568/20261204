package api

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"l10nsignoff/internal/l10n"
)

func newTestClient(t *testing.T, flaky map[string]int) (*Client, *Server, *l10n.Store) {
	t.Helper()
	store := l10n.NewStore()
	srv := NewServer(store)
	for endpoint, n := range flaky {
		srv.FailNext(endpoint, n)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	client := NewClient(ts.URL)
	client.Retry = l10n.RetryConfig{
		MaxAttempts: 5,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
		Sleep:       func(time.Duration) {},
	}
	return client, srv, store
}

func prepareLanguage(t *testing.T, c *Client, lang string) {
	t.Helper()
	if _, err := c.UpsertSource("greeting", "Hello welcome"); err != nil {
		t.Fatal(err)
	}
	if err := c.Do("POST", "/api/languages/"+lang+"/steps",
		stepsReq{Steps: []string{"translator", "reviewer"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Do("POST", "/api/translations/"+lang,
		translationReq{Key: "greeting", Text: "Hallo"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"translator", "reviewer"} {
		if err := c.Do("POST", "/api/reviews/"+lang+"/"+step,
			approveReq{By: "owner"}, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClientRetriesTransientThenSignsOff(t *testing.T) {
	// Sign-off endpoint fails twice (503) then succeeds.
	client, srv, _ := newTestClient(t, map[string]int{"POST /api/signoffs": 2})
	prepareLanguage(t, client, "de-DE")

	so, err := client.SignOff("de-DE", "lead")
	if err != nil {
		t.Fatalf("expected retry to recover, got %v", err)
	}
	if so.Lang != "de-DE" || so.Invalidated {
		t.Fatalf("unexpected sign-off: %+v", so)
	}
	if srv.flaky["POST /api/signoffs"] != 0 {
		t.Fatal("transient failures should have been consumed by retries")
	}

	// Re-verify: idempotent, returns the same object, no duplicate.
	again, err := client.SignOff("de-DE", "lead")
	if err != nil {
		t.Fatal(err)
	}
	if again.At != so.At {
		t.Fatal("repeat sign-off must return the same object")
	}
}

func TestClientDoesNotRetryPermanentError(t *testing.T) {
	client, _, _ := newTestClient(t, nil)
	// No steps configured -> 409 conflict, must surface immediately.
	_, err := client.SignOff("fr-FR", "lead")
	var ce *l10n.ConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("expected non-retriable conflict, got %v", err)
	}
}

func TestClientReturnsErrorWhenRetryBudgetExhausted(t *testing.T) {
	// More failures than the client's attempt budget -> retriable error surfaces.
	client, _, _ := newTestClient(t, map[string]int{"POST /api/sources": 99})
	_, err := client.UpsertSource("greeting", "Hello")
	var te *l10n.TransientError
	if !errors.As(err, &te) {
		t.Fatalf("expected retriable error after exhaustion, got %v", err)
	}
}

func TestSourceChangeReportsAffectedLanguagesViaAPI(t *testing.T) {
	client, _, _ := newTestClient(t, nil)
	prepareLanguage(t, client, "de-DE")
	prepareLanguage(t, client, "ja-JP")
	if _, err := client.SignOff("de-DE", "lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.SignOff("ja-JP", "lead"); err != nil {
		t.Fatal(err)
	}

	rep, err := client.UpsertSource("greeting", "Hello updated welcome")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.ChangedKeys) != 1 || rep.ChangedKeys[0] != "greeting" {
		t.Fatalf("expected exact affected key, got %v", rep.ChangedKeys)
	}
	if len(rep.AffectedLanguages) != 2 {
		t.Fatalf("both languages must be affected, got %v", rep.AffectedLanguages)
	}
}

func TestRestoreEndpointUpserts(t *testing.T) {
	client, _, store := newTestClient(t, nil)
	prepareLanguage(t, client, "de-DE")
	snap := store.Snapshot()

	var first l10n.RestoreReport
	if err := client.Do("POST", "/api/restore",
		restoreReq{Snapshot: snap}, &first); err != nil {
		t.Fatal(err)
	}
	if first.SourcesCreated != 0 || first.SourcesUpdated != 1 {
		t.Fatalf("restore must update existing source, got %+v", first)
	}
	if len(store.SourceKeys()) != 1 {
		t.Fatal("restore must not duplicate objects")
	}
}
