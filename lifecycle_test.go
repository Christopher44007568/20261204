package research

import (
	"testing"
	"time"
)

type testClock struct {
	now time.Time
}

func (c *testClock) Now() time.Time          { return c.now }
func (c *testClock) advance(d time.Duration) { c.now = c.now.Add(d) }

func newTestService() (*Service, *testClock) {
	clock := &testClock{now: time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)}
	return NewServiceWithClock(clock), clock
}

func mustStudy(t *testing.T, service *Service, key string) *Study {
	t.Helper()
	study, err := service.CreateStudy(StudyInput{
		BusinessKey: key, Name: "Competitor pricing", Competitor: "Acme",
	})
	if err != nil {
		t.Fatal(err)
	}
	return study
}

func mustSource(t *testing.T, service *Service, key, version string) *Source {
	t.Helper()
	source, err := service.AddSource(SourceInput{
		BusinessKey: key, Title: "Public pricing page",
		Locator: "https://example.test/" + key, Version: version,
		Metadata: map[string]string{"region": "global"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func TestEvidenceDeduplicationAndSharedInvalidation(t *testing.T) {
	service, clock := newTestService()
	study := mustStudy(t, service, "CMP-100")
	source1 := mustSource(t, service, "SRC-100", "v1")
	source2 := mustSource(t, service, "SRC-101", "v2")
	observedAt := clock.Now()

	first, err := service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Enterprise plan starts at 99 USD",
		SourceIDs: []string{source1.ID}, ObservedAt: observedAt,
		Freshness: FreshnessFresh,
	})
	if err != nil {
		t.Fatal(err)
	}
	merged, err := service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Enterprise plan starts at 99 USD",
		SourceIDs: []string{source2.ID}, ObservedAt: observedAt,
		Freshness: FreshnessFresh,
	})
	if err != nil {
		t.Fatal(err)
	}
	if merged.ID != first.ID {
		t.Fatalf("duplicate evidence created a new record: %s vs %s", first.ID, merged.ID)
	}
	if len(merged.SourceIDs) != 2 {
		t.Fatalf("source set was not merged: %+v", merged.SourceIDs)
	}

	conclusion, err := service.CreateConclusion(ConclusionInput{
		StudyID: study.ID, Text: "Acme targets mid-market enterprises",
		EvidenceIDs: []string{merged.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AttachEvidence(conclusion.ID, AttachEvidenceInput{EvidenceID: merged.ID}); err != nil {
		t.Fatal(err)
	}
	attached, err := service.GetConclusion(conclusion.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attached.EvidenceIDs) != 1 {
		t.Fatalf("duplicate evidence reference created: %+v", attached.EvidenceIDs)
	}
	if _, err := service.ConfirmConclusion(conclusion.ID, ConfirmConclusionInput{Reviewer: "alice"}); err != nil {
		t.Fatal(err)
	}

	clock.advance(time.Minute)
	freshnessResult, err := service.SetEvidenceFreshness(merged.ID, FreshnessStale)
	if err != nil {
		t.Fatal(err)
	}
	if len(freshnessResult.AffectedConclusionIDs) != 1 || freshnessResult.AffectedConclusionIDs[0] != conclusion.ID {
		t.Fatalf("freshness change did not invalidate the conclusion: %+v", freshnessResult)
	}
	afterChange, _ := service.GetConclusion(conclusion.ID)
	if afterChange.Status != ConclusionPendingReview {
		t.Fatalf("conclusion should be pending review, got %s", afterChange.Status)
	}

	second, err := service.CreateConclusion(ConclusionInput{
		StudyID: study.ID, Text: "Acme has no on-premise option",
		EvidenceIDs: []string{merged.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = service.ConfirmConclusion(second.ID, ConfirmConclusionInput{Reviewer: "bob"})
	deletion, err := service.RemoveEvidence(merged.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(deletion.AffectedConclusionIDs) != 2 {
		t.Fatalf("shared evidence deletion must list all conclusions: %+v", deletion)
	}
	for _, id := range deletion.AffectedConclusionIDs {
		conclusion, _ := service.GetConclusion(id)
		if conclusion.Status != ConclusionPendingReview {
			t.Fatalf("conclusion %s should be pending review", id)
		}
	}
}

func TestNewEvidenceNeverAutoConfirms(t *testing.T) {
	service, clock := newTestService()
	study := mustStudy(t, service, "CMP-200")
	source := mustSource(t, service, "SRC-200", "v1")
	evidence, err := service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Free trial lasts 14 days",
		SourceIDs: []string{source.ID}, ObservedAt: clock.Now(),
		Freshness: FreshnessFresh,
	})
	if err != nil {
		t.Fatal(err)
	}
	conclusion, err := service.CreateConclusion(ConclusionInput{
		StudyID: study.ID, Text: "Trial length is 14 days",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AttachEvidence(conclusion.ID, AttachEvidenceInput{EvidenceID: evidence.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ := service.GetConclusion(conclusion.ID)
	if got.Status != ConclusionPendingReview {
		t.Fatalf("adding evidence auto-confirmed conclusion: %s", got.Status)
	}
	if _, err := service.ConfirmConclusion(conclusion.ID, ConfirmConclusionInput{Reviewer: "alice"}); err != nil {
		t.Fatal(err)
	}
	got, _ = service.GetConclusion(conclusion.ID)
	if got.Status != ConclusionConfirmed {
		t.Fatalf("explicit confirmation failed: %s", got.Status)
	}
}
