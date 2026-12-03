package research

import (
	"testing"
)

func TestDeletedSourceRemainsTraceable(t *testing.T) {
	service, clock := newTestService()
	study := mustStudy(t, service, "CMP-300")
	source, err := service.AddSource(SourceInput{
		BusinessKey: "SAMPLE-300", Title: "Vendor pricing API",
		Locator: "internal://pricing/300", Version: "v7",
		Metadata: map[string]string{"endpoint": "/pricing", "tenant": "acme"},
	})
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Seat-based pricing is 12 USD",
		SourceIDs: []string{source.ID}, ObservedAt: clock.Now(),
		Freshness: FreshnessFresh,
	})
	if err != nil {
		t.Fatal(err)
	}
	conclusion, err := service.CreateConclusion(ConclusionInput{
		StudyID: study.ID, Text: "Acme charges per seat",
		EvidenceIDs: []string{evidence.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = service.ConfirmConclusion(conclusion.ID, ConfirmConclusionInput{Reviewer: "alice"})

	if _, err := service.PutResponseSample(ResponseSample{
		BusinessKey: "SAMPLE-300", SourceID: source.ID, SourceVersion: "v7",
		Payload:  map[string]any{"seatPrice": 12},
		Metadata: map[string]string{"endpoint": "/pricing"},
	}); err != nil {
		t.Fatal(err)
	}
	deletion, err := service.DeleteSource(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(deletion.AffectedConclusionIDs) != 1 {
		t.Fatalf("source deletion must list affected conclusions: %+v", deletion)
	}

	deletedSource, err := service.GetSource(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !deletedSource.Deleted || deletedSource.Version != "v7" {
		t.Fatalf("deleted source snapshot was lost: %+v", deletedSource)
	}
	sample, err := service.SampleByBusinessKey("SAMPLE-300")
	if err != nil {
		t.Fatal(err)
	}
	if sample.SourceVersion != "v7" || sample.Metadata["endpoint"] != "/pricing" {
		t.Fatalf("sample metadata was not preserved: %+v", sample)
	}

	_, err = service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Seat price changed",
		SourceIDs: []string{source.ID}, ObservedAt: clock.Now(),
		Freshness: FreshnessFresh,
	})
	if err == nil {
		t.Fatal("expected collection from deleted source to fail")
	}
	failures := service.ListCollectionFailures("SAMPLE-300")
	if len(failures) != 1 {
		t.Fatalf("expected one failure record, got %+v", failures)
	}
	failure := failures[0]
	if failure.InputSource.BusinessKey != "SAMPLE-300" || failure.SourceVersion != "v7" ||
		failure.InputSource.Metadata["tenant"] != "acme" {
		t.Fatalf("failure did not retain input source/version: %+v", failure)
	}
}

func TestReportPreservesSourceChain(t *testing.T) {
	service, clock := newTestService()
	study := mustStudy(t, service, "CMP-400")
	source1 := mustSource(t, service, "SRC-400", "v1")
	source2 := mustSource(t, service, "SRC-401", "v2")
	observedAt := clock.Now()
	evidence, err := service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Feature matrix excludes SSO",
		SourceIDs: []string{source1.ID}, ObservedAt: observedAt,
		Freshness: FreshnessAging,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Feature matrix excludes SSO",
		SourceIDs: []string{source2.ID}, ObservedAt: observedAt,
		Freshness: FreshnessAging,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AddSource(SourceInput{
		ID: source2.ID, BusinessKey: source2.BusinessKey,
		Title: source2.Title, Locator: source2.Locator, Version: "v9",
	}); err != nil {
		t.Fatal(err)
	}
	conclusion, err := service.CreateConclusion(ConclusionInput{
		StudyID: study.ID, Text: "SSO is only available on the enterprise tier",
		EvidenceIDs: []string{evidence.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ConfirmConclusion(conclusion.ID, ConfirmConclusionInput{Reviewer: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DeleteSource(source2.ID); err != nil {
		t.Fatal(err)
	}
	report, err := service.ExportReport(study.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Conclusions) != 1 {
		t.Fatalf("expected one conclusion in report: %+v", report)
	}
	item := report.Conclusions[0]
	if item.Status != ConclusionPendingReview {
		t.Fatalf("report should reflect pending review after source deletion: %s", item.Status)
	}
	if len(item.SourceChain) != 2 {
		t.Fatalf("source chain is incomplete: %+v", item.SourceChain)
	}
	var deletedSeen bool
	for _, link := range item.SourceChain {
		if link.BusinessKey == "SRC-401" && link.Version == "v2" && link.Deleted {
			deletedSeen = true
		}
	}
	if !deletedSeen {
		t.Fatalf("deleted source missing from source chain: %+v", item.SourceChain)
	}
}

func TestCollectionFailureCanBeFetchedByID(t *testing.T) {
	service, clock := newTestService()
	study := mustStudy(t, service, "CMP-500")
	source := mustSource(t, service, "SAMPLE-500", "v3")
	if _, err := service.DeleteSource(source.ID); err != nil {
		t.Fatal(err)
	}
	_, err := service.AddEvidence(AddEvidenceInput{
		StudyID: study.ID, Observation: "Late observation",
		SourceIDs: []string{source.ID}, ObservedAt: clock.Now(),
	})
	if err == nil {
		t.Fatal("expected failure")
	}
	failures := service.ListCollectionFailures("SAMPLE-500")
	if len(failures) == 0 {
		t.Fatal("failure was not archived")
	}
	byID, err := service.GetCollectionFailure(failures[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if byID.SourceVersion != "v3" {
		t.Fatalf("version lost: %+v", byID)
	}
}
