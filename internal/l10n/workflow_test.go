package l10n

import "testing"

func TestTermCheckLocatesDifferencesAndReRuns(t *testing.T) {
	s := newTestStore(t)
	mustSource(t, s, "greeting", "Hello welcome")
	must(t, s.ConfigureSteps("de-DE", []string{"translator"}))
	must(t, s.UpsertTranslation("de-DE", "greeting", "Hallo"))

	// Glossary requires "Willkommen" whenever the source mentions "welcome".
	v, err := s.UpdateGlossary("de-DE", []TermRule{{SourceTerm: "welcome", RequiredTerm: "Willkommen"}})
	must(t, err)
	if len(v) != 1 || v[0].Key != "greeting" || v[0].RequiredTerm != "Willkommen" {
		t.Fatalf("expected one located violation, got %+v", v)
	}

	// Fix the translation; term check now passes without touching other langs.
	must(t, s.UpsertTranslation("de-DE", "greeting", "Hallo Willkommen"))
	if got := s.TermViolations("de-DE"); len(got) != 0 {
		t.Fatalf("expected no violations after fix, got %+v", got)
	}

	// A later glossary update re-locates differences and bumps the version.
	verBefore := s.GlossaryVersion("de-DE")
	v2, err := s.UpdateGlossary("de-DE", []TermRule{{SourceTerm: "welcome", RequiredTerm: "Moin"}})
	must(t, err)
	if s.GlossaryVersion("de-DE") <= verBefore {
		t.Fatal("glossary version must increase on update")
	}
	if len(v2) != 1 || v2[0].RequiredTerm != "Moin" {
		t.Fatalf("glossary update must re-locate differences, got %+v", v2)
	}
}

func TestGlossaryUpdateOnlyAffectsTargetLanguage(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)
	_, err := s.UpdateGlossary("en-US", []TermRule{{SourceTerm: "welcome", RequiredTerm: "w"}})
	must(t, err)
	en, _ := s.Status("en-US")
	ja, _ := s.Status("ja-JP")
	if en.SignOff.Valid() {
		t.Fatal("target language sign-off must be invalidated by glossary update")
	}
	if !ja.SignOff.Valid() {
		t.Fatal("other language sign-off must be preserved")
	}
}

func TestRollbackPreservesOtherLanguages(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)
	must(t, s.Rollback("ja-JP"))

	ja, _ := s.Status("ja-JP")
	en, _ := s.Status("en-US")
	if ja.SignOff.Valid() {
		t.Fatal("rolled-back language must be invalid")
	}
	if !ja.SignOff.Invalidated || !containsStr(ja.SignOff.InvalidationReasons, ReasonRolledBack) {
		t.Fatal("rollback reason must be recorded")
	}
	for _, step := range ja.Steps {
		if step.Approved {
			t.Fatal("rolled-back language steps must be reset")
		}
	}
	if !en.SignOff.Valid() {
		t.Fatal("other language conclusion must survive rollback")
	}

	// Re-approve and re-sign ja-JP: independent of en-US.
	must(t, s.ApproveStep("ja-JP", "translator", "t"))
	must(t, s.ApproveStep("ja-JP", "reviewer", "r"))
	if _, err := s.SignOff("ja-JP", "lead"); err != nil {
		t.Fatalf("re-signoff after rollback: %v", err)
	}
}

func TestSignOffRejectsIncompleteGates(t *testing.T) {
	s := newTestStore(t)
	mustSource(t, s, "k", "v")
	must(t, s.ConfigureSteps("fr-FR", []string{"translator", "reviewer"}))
	must(t, s.UpsertTranslation("fr-FR", "k", "w"))
	if _, err := s.SignOff("fr-FR", "lead"); !IsConflict(err) {
		t.Fatalf("expected conflict for pending steps, got %v", err)
	}
	must(t, s.ApproveStep("fr-FR", "translator", "t"))
	if _, err := s.SignOff("fr-FR", "lead"); !IsConflict(err) {
		t.Fatalf("expected conflict with one step pending, got %v", err)
	}
}

func TestPublishReadinessListsNotResignedOff(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)

	// Invalidate only en-US by changing a key that ja-JP does not reference.
	mustSource(t, s, "only-en", "English only source")
	must(t, s.UpsertTranslation("en-US", "only-en", "english"))
	_, err := s.UpsertSource("only-en", "English only source updated")
	must(t, err)

	rep := s.PublishReadiness()
	if !containsStr(rep.NotReSignedOff, "en-US") {
		t.Fatalf("en-US must be listed as not re-signed off: %+v", rep)
	}
	if containsStr(rep.NotReSignedOff, "ja-JP") {
		t.Fatalf("ja-JP is still signed off: %+v", rep)
	}
	if s.CanPublish() {
		t.Fatal("publishing must be blocked while a language is not re-signed off")
	}
}

func TestSignOffIdempotent(t *testing.T) {
	s := newTestStore(t)
	seedLanguages(t, s)
	first, _ := s.Status("en-US")
	again, err := s.SignOff("en-US", "lead")
	must(t, err)
	if again.At != first.SignOff.At {
		t.Fatal("re-submitting a valid sign-off must return the same object, not duplicate")
	}
}

func containsStr(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func IsConflict(err error) bool {
	_, ok := err.(*ConflictError)
	return ok
}
