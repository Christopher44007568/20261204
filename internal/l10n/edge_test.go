package l10n

import "testing"

func TestBatchSourceChangeAggregatesKeys(t *testing.T) {
	s := newTestStore(t)
	mustSource(t, s, "a", "alpha")
	mustSource(t, s, "b", "beta")
	must(t, s.ConfigureSteps("es-ES", []string{"reviewer"}))
	must(t, s.UpsertTranslation("es-ES", "a", "alfa"))

	rep, err := s.UpsertSources(map[string]string{
		"a": "alpha-updated",
		"b": "beta-updated",
		"c": "gamma",
	})
	must(t, err)

	want := map[string]bool{"a": true, "b": true, "c": true}
	if len(rep.ChangedKeys) != 3 {
		t.Fatalf("expected 3 changed keys, got %v", rep.ChangedKeys)
	}
	for _, k := range rep.ChangedKeys {
		if !want[k] {
			t.Fatalf("unexpected changed key %q", k)
		}
	}
	// es-ES only references "a"; b and c must not invalidate it twice beyond
	// the single "a" reference.
	if got := rep.AffectedLanguages["es-ES"]; len(got) != 1 || got[0] != "a" {
		t.Fatalf("es-ES should only be affected by key a, got %v", got)
	}
}

func TestMissingKeysBlockSignOff(t *testing.T) {
	s := newTestStore(t)
	mustSource(t, s, "k1", "one")
	mustSource(t, s, "k2", "two")
	must(t, s.ConfigureSteps("it-IT", []string{"reviewer"}))
	must(t, s.UpsertTranslation("it-IT", "k1", "uno"))
	must(t, s.ApproveStep("it-IT", "reviewer", "r"))

	if _, err := s.SignOff("it-IT", "lead"); !IsConflict(err) {
		t.Fatalf("missing translation must block sign-off, got %v", err)
	}
	st, _ := s.Status("it-IT")
	if len(st.MissingKeys) != 1 || st.MissingKeys[0] != "k2" {
		t.Fatalf("missing key k2 must be reported, got %v", st.MissingKeys)
	}
}

func TestTermViolationsBlockSignOff(t *testing.T) {
	s := newTestStore(t)
	mustSource(t, s, "greeting", "Hello welcome")
	must(t, s.ConfigureSteps("nl-NL", []string{"reviewer"}))
	must(t, s.UpsertTranslation("nl-NL", "greeting", "Hallo"))
	must(t, s.ApproveStep("nl-NL", "reviewer", "r"))
	_, err := s.UpdateGlossary("nl-NL", []TermRule{{SourceTerm: "welcome", RequiredTerm: "Welkom"}})
	must(t, err)

	if _, err := s.SignOff("nl-NL", "lead"); !IsConflict(err) {
		t.Fatalf("term violations must block sign-off, got %v", err)
	}
}

func TestUnknownLanguageOperationsFail(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Status("xx"); !IsConflict(err) {
		t.Fatalf("unknown language status must conflict, got %v", err)
	}
	if err := s.Rollback("xx"); !IsConflict(err) {
		t.Fatalf("unknown language rollback must conflict, got %v", err)
	}
}
