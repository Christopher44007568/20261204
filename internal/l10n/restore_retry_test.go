package l10n

import (
	"errors"
	"testing"
	"time"
)

func TestRestoreUpsertsInsteadOfDuplicating(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)
	snap := s.Snapshot()

	// Mutate an existing source in the snapshot, then restore twice.
	modified := snap.Sources["greeting"]
	modified.Text = "restored welcome text"
	snap.Sources["greeting"] = modified

	first := s.Restore(snap, RestoreFilter{})
	if first.SourcesUpdated < 1 || first.SourcesCreated != 0 {
		t.Fatalf("existing sources must be updated, got %+v", first)
	}
	second := s.Restore(snap, RestoreFilter{})
	if second.SourcesCreated != 0 || second.SourcesUpdated < 1 {
		t.Fatalf("second restore must still update in place, got %+v", second)
	}
	if len(s.sources) != len(snap.Sources) {
		t.Fatalf("restore must not duplicate sources: have %d want %d",
			len(s.sources), len(snap.Sources))
	}
	got, _ := s.Source("greeting")
	if got.Text != "restored welcome text" {
		t.Fatalf("restored value not applied, got %q", got.Text)
	}

	// Translation maps keep one entry per (lang,key), never duplicated.
	if len(s.translations["en-US"]) != 2 {
		t.Fatalf("translations must be upserted by key, got %d", len(s.translations["en-US"]))
	}
}

func TestRestoreFilterLimitsScope(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)
	snap := s.Snapshot()

	rep := s.Restore(snap, RestoreFilter{Languages: []string{"ja-JP"}})
	if rep.SourcesCreated != 0 {
		t.Fatalf("no new sources expected, got %+v", rep)
	}
	if rep.TranslationsCreated != 0 && rep.TranslationsUpdated != 0 {
		// already present -> updates allowed only for ja-JP
	}

	// Only ja-JP steps/sign-offs should be touched; en-US remains valid.
	en, _ := s.Status("en-US")
	if !en.SignOff.Valid() {
		t.Fatal("filtered restore must leave en-US untouched")
	}
}

func TestRetrySucceedsAfterTransientFailures(t *testing.T) {
	attempts := 0
	cfg := RetryConfig{
		MaxAttempts: 4,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
		Sleep:       func(time.Duration) {},
	}
	err := Retry(cfg, func(attempt int) error {
		attempts++
		if attempt < 3 {
			return transient("boom %d", attempt)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retry should eventually succeed, got %v", err)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
}

func TestRetryDoesNotRetryPermanentErrors(t *testing.T) {
	attempts := 0
	cfg := RetryConfig{MaxAttempts: 5, Sleep: func(time.Duration) {}}
	err := Retry(cfg, func(int) error {
		attempts++
		return validation("bad request")
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected validation error, got %v", err)
	}
	if attempts != 1 {
		t.Fatalf("permanent error must not be retried, got %d attempts", attempts)
	}
}

func TestRetryExhaustsBudget(t *testing.T) {
	attempts := 0
	cfg := RetryConfig{MaxAttempts: 3, Sleep: func(time.Duration) {}}
	err := Retry(cfg, func(int) error {
		attempts++
		return transient("still down")
	})
	if !IsRetriable(err) {
		t.Fatalf("expected retriable error after exhaustion, got %v", err)
	}
	if attempts != 3 {
		t.Fatalf("budget of 3 attempts expected, used %d", attempts)
	}
}

func TestRetryResultReturnsValue(t *testing.T) {
	cfg := RetryConfig{MaxAttempts: 3, Sleep: func(time.Duration) {}}
	v, err := RetryResult(cfg, func(attempt int) (string, error) {
		if attempt == 1 {
			return "", transient("first call fails")
		}
		return "ok", nil
	})
	if err != nil || v != "ok" {
		t.Fatalf("expected ok, got %q %v", v, err)
	}
}
