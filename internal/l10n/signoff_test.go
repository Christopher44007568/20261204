package l10n

import (
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	clock := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return NewStore().withClock(func() time.Time {
		clock = clock.Add(time.Second)
		return clock
	})
}

// seedLanguages configures en-US and ja-JP with independent review steps and
// fully valid translations, then signs both off.
func seedLanguages(t *testing.T, s *Store) {
	t.Helper()
	mustSource(t, s, "greeting", "Hello welcome")
	mustSource(t, s, "farewell", "Good bye")

	for _, lang := range []string{"en-US", "ja-JP"} {
		must(t, s.ConfigureSteps(lang, []string{"translator", "reviewer"}))
		must(t, s.UpsertTranslation(lang, "greeting", "x-welcome"))
		must(t, s.UpsertTranslation(lang, "farewell", "x-bye"))
		must(t, s.ApproveStep(lang, "translator", "t"))
		must(t, s.ApproveStep(lang, "reviewer", "r"))
		if _, err := s.SignOff(lang, "lead"); err != nil {
			t.Fatalf("initial signoff %s: %v", lang, err)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func mustSource(t *testing.T, s *Store, key, text string) {
	t.Helper()
	if _, err := s.UpsertSource(key, text); err != nil {
		t.Fatalf("upsert source %q: %v", key, err)
	}
}

func TestSourceChangeInvalidatesOnlyReferencingLanguages(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)

	// Only en-US references a brand new key via its translation.
	mustSource(t, s, "promo", "Winter sale")
	must(t, s.UpsertTranslation("en-US", "promo", "winter"))

	rep, err := s.UpsertSource("greeting", "Hello there friend")
	must(t, err)

	if len(rep.ChangedKeys) != 1 || rep.ChangedKeys[0] != "greeting" {
		t.Fatalf("expected exact changed key [greeting], got %v", rep.ChangedKeys)
	}
	affected := map[string]bool{}
	for lang, keys := range rep.AffectedLanguages {
		affected[lang] = true
		if len(keys) != 1 || keys[0] != "greeting" {
			t.Fatalf("language %s should list only greeting, got %v", lang, keys)
		}
	}
	if !affected["en-US"] || !affected["ja-JP"] {
		t.Fatalf("both referencing languages must be flagged, got %v", affected)
	}

	en, _ := s.Status("en-US")
	ja, _ := s.Status("ja-JP")
	if en.SignOff.Valid() || ja.SignOff.Valid() {
		t.Fatal("both languages must be invalidated by the shared source change")
	}

	// A key only en-US references must not touch ja-JP.
	rep2, err := s.UpsertSource("promo", "Winter mega sale")
	must(t, err)
	if langs := rep2.AffectedLanguages; len(langs) != 1 || langs["en-US"] == nil {
		t.Fatalf("promo change must only affect en-US, got %v", langs)
	}
}

func TestTranslationEditIsolatesLanguages(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)

	must(t, s.UpsertTranslation("ja-JP", "greeting", "changed-welcome"))

	ja, _ := s.Status("ja-JP")
	en, _ := s.Status("en-US")
	if ja.SignOff.Valid() {
		t.Fatal("edited language must be invalidated")
	}
	if !en.SignOff.Valid() {
		t.Fatal("unaffected language sign-off must remain valid")
	}

	// Re-editing ja-JP again must not create a second object or touch en-US.
	beforeEn := en.SignOff.At
	must(t, s.UpsertTranslation("ja-JP", "greeting", "changed-again"))
	en2, _ := s.Status("en-US")
	if en2.SignOff.At != beforeEn {
		t.Fatal("en-US sign-off object must not be overwritten")
	}
	if len(s.translations["ja-JP"]) != 2 {
		t.Fatalf("translation must update in place, got %d entries", len(s.translations["ja-JP"]))
	}
}

func TestNoInvalidationOnUnchangedContent(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)
	rep, err := s.UpsertSource("greeting", "Hello welcome")
	must(t, err)
	if len(rep.ChangedKeys) != 0 {
		t.Fatalf("unchanged source must report no keys, got %v", rep.ChangedKeys)
	}
	en, _ := s.Status("en-US")
	if !en.SignOff.Valid() {
		t.Fatal("unchanged content must not invalidate sign-off")
	}
}
