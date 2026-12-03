package compliance

import (
	"testing"
	"time"
)

var testSeedAt = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

func newTestService() (*Service, *time.Time) {
	now := testSeedAt.Add(time.Hour)
	return NewService(Options{Clock: func() time.Time { return now }}), &now
}

func checklistItem(t *testing.T, svc *Service, personID, courseID string) ChecklistItem {
	t.Helper()
	checklist, err := svc.Checklist(personID)
	if err != nil {
		t.Fatalf("checklist: %v", err)
	}
	for _, item := range checklist.Items {
		if item.CourseID == courseID {
			return item
		}
	}
	t.Fatalf("course %s not found in checklist for %s", courseID, personID)
	return ChecklistItem{}
}

func firstPersonID(t *testing.T, svc *Service, role Role) string {
	t.Helper()
	for _, p := range svc.ListPeople() {
		if p.Role == role {
			return p.ID
		}
	}
	t.Fatalf("person with role %s not found", role)
	return ""
}

func TestRoleChecklistsAreRoleSpecific(t *testing.T) {
	svc, _ := newTestService()
	tests := []struct {
		person string
		count  int
	}{
		{"person-1001", 2},
		{"person-1002", 3},
		{"person-1003", 2},
	}
	for _, tc := range tests {
		checklist, err := svc.Checklist(tc.person)
		if err != nil {
			t.Fatal(err)
		}
		if len(checklist.Items) != tc.count {
			t.Fatalf("%s has %d items, want %d", tc.person, len(checklist.Items), tc.count)
		}
	}
}

func TestCompletionRequiresMatchingVerifiedEvidence(t *testing.T) {
	svc, _ := newTestService()
	item := checklistItem(t, svc, "person-1001", "course-security")

	if _, _, err := svc.Complete(item.ConfirmationID, CompleteRequest{}); err == nil {
		t.Fatal("completion without evidence unexpectedly succeeded")
	} else if err.(*DomainError).Code != "evidence_required" {
		t.Fatalf("unexpected error: %v", err)
	}

	privacy := checklistItem(t, svc, "person-1001", "course-privacy")
	ev := addEvidenceFor(t, svc, "person-1001", privacy, "privacy-cert")
	if _, _, err := svc.Complete(item.ConfirmationID, CompleteRequest{EvidenceID: ev.ID}); err == nil {
		t.Fatal("mismatched evidence unexpectedly completed security training")
	} else if err.(*DomainError).Code != "evidence_mismatch" {
		t.Fatalf("unexpected error: %v", err)
	}

	securityEv := addEvidenceFor(t, svc, "person-1001", item, "security-cert")
	completed, _, err := svc.Complete(item.ConfirmationID, CompleteRequest{EvidenceID: securityEv.ID})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if completed.Status != StatusCompleted || completed.ExpiresAt == nil {
		t.Fatalf("unexpected completed confirmation: %+v", completed)
	}

	if err := svc.DeleteEvidence(securityEv.ID); err != nil {
		t.Fatal(err)
	}
	after := checklistItem(t, svc, "person-1001", "course-security")
	if after.Status != StatusEvidenceMissing {
		t.Fatalf("missing evidence displayed as %s, want %s", after.Status, StatusEvidenceMissing)
	}
}

func addEvidenceFor(t *testing.T, svc *Service, personID string, item ChecklistItem, reference string) Evidence {
	t.Helper()
	result, err := svc.AddEvidence(EvidenceRequest{
		PersonID:          personID,
		CourseID:          item.CourseID,
		TrainingVersionID: item.TrainingVersionID,
		Kind:              "certificate",
		Reference:         reference,
	})
	if err != nil {
		t.Fatalf("add evidence: %v", err)
	}
	return result.Evidence
}

func TestVersionUpdateExpiresOnlyRelatedChecklistAndPreservesHistory(t *testing.T) {
	svc, now := newTestService()
	bob := "person-1002"
	securityV1 := checklistItem(t, svc, bob, "course-security")
	privacyV1 := checklistItem(t, svc, bob, "course-privacy")
	for _, item := range []ChecklistItem{securityV1, privacyV1} {
		ev := addEvidenceFor(t, svc, bob, item, item.CourseID+"-v1")
		if _, _, err := svc.Complete(item.ConfirmationID, CompleteRequest{EvidenceID: ev.ID}); err != nil {
			t.Fatalf("complete %s: %v", item.CourseID, err)
		}
	}

	*now = testSeedAt.Add(2 * time.Hour)
	published, err := svc.PublishVersion(PublishVersionRequest{
		CourseID:         "course-security",
		Title:            "Security Fundamentals",
		Version:          2,
		ApplicableRoles:  []Role{RoleEmployee, RoleManager, RoleFinance},
		DueAfterDays:     30,
		ExpiresAfterDays: 365,
	})
	if err != nil {
		t.Fatalf("publish version: %v", err)
	}
	if published.ExpiredCount != 3 || published.NewChecklistItems != 3 {
		t.Fatalf("unexpected publish result: %+v", published)
	}

	current := checklistItem(t, svc, bob, "course-security")
	if current.TrainingVersion != 2 || current.Status != StatusPending {
		t.Fatalf("expected pending security v2, got %+v", current)
	}
	privacy := checklistItem(t, svc, bob, "course-privacy")
	if privacy.Status != StatusCompleted || privacy.TrainingVersion != 1 {
		t.Fatalf("unrelated privacy checklist changed: %+v", privacy)
	}

	history, err := svc.History(bob, published.Version.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || len(history[0].CompletedBy) != 0 {
		t.Fatalf("new version should not have historical completion yet: %+v", history)
	}
	historyV1, err := svc.History(bob, securityV1.TrainingVersionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(historyV1) != 1 {
		t.Fatalf("expected one historical snapshot, got %d", len(historyV1))
	}
	if historyV1[0].Items[0].Status != StatusExpired {
		t.Fatalf("old security confirmation status = %s, want expired", historyV1[0].Items[0].Status)
	}
	if len(historyV1[0].CompletedBy) != 1 || historyV1[0].CompletedBy[0] != "Bob Li" {
		t.Fatalf("historical completer was not retained: %+v", historyV1[0].CompletedBy)
	}

	newItem := checklistItem(t, svc, bob, "course-security")
	newEv := addEvidenceFor(t, svc, bob, newItem, "security-v2")
	if _, _, err := svc.Complete(newItem.ConfirmationID, CompleteRequest{EvidenceID: newEv.ID}); err != nil {
		t.Fatalf("retraining completion: %v", err)
	}
	if got := checklistItem(t, svc, bob, "course-security"); got.Status != StatusCompleted {
		t.Fatalf("retraining status = %s, want completed", got.Status)
	}
	if got := checklistItem(t, svc, bob, "course-privacy"); got.TrainingVersionID != privacy.TrainingVersionID {
		t.Fatalf("retraining changed unrelated checklist: %+v", got)
	}
}

func TestBulkCompletionCannotFillMissingEvidence(t *testing.T) {
	svc, _ := newTestService()
	if _, err := svc.BatchComplete(BatchCompleteRequest{Role: RoleEmployee}); err == nil {
		t.Fatal("role-only batch completion unexpectedly succeeded")
	} else if err.(*DomainError).Code != "batch_evidence_required" {
		t.Fatalf("unexpected error: %v", err)
	}

	bob := firstPersonID(t, svc, RoleManager)
	aliceSecurity := checklistItem(t, svc, "person-1001", "course-security")
	aliceEv := addEvidenceFor(t, svc, "person-1001", aliceSecurity, "alice-security")
	_, err := svc.BatchComplete(BatchCompleteRequest{
		PersonIDs:   []string{"person-1001", bob},
		EvidenceIDs: map[string]string{aliceSecurity.ConfirmationID: aliceEv.ID},
	})
	if err == nil {
		t.Fatal("batch with missing evidence unexpectedly succeeded")
	}
	if err.(*DomainError).Code != "batch_evidence_required" {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := checklistItem(t, svc, "person-1001", "course-security"); got.Status != StatusPending {
		t.Fatalf("partial batch mutation occurred: %+v", got)
	}
	if got := checklistItem(t, svc, bob, "course-security"); got.Status != StatusPending {
		t.Fatalf("batch changed missing-evidence confirmation: %+v", got)
	}
}

func TestReminderDispatchIsIdempotent(t *testing.T) {
	svc, _ := newTestService()
	first, err := svc.DispatchReminders(testSeedAt)
	if err != nil {
		t.Fatal(err)
	}
	if first.DispatchedCount == 0 {
		t.Fatal("expected reminders at seeded due thresholds")
	}
	second, err := svc.DispatchReminders(testSeedAt)
	if err != nil {
		t.Fatal(err)
	}
	if second.DispatchedCount != 0 {
		t.Fatalf("reminders dispatched twice: %d", second.DispatchedCount)
	}
	if second.DuplicateSkipped < first.DispatchedCount {
		t.Fatalf("duplicate skip count %d is less than first dispatch %d", second.DuplicateSkipped, first.DispatchedCount)
	}

	for _, reminder := range svc.Reminders() {
		if reminder.Status == "dispatched" {
			continue
		}
		if reminder.Status == "pending" && !reminder.ScheduledFor.After(testSeedAt) {
			t.Fatalf("due reminder was not dispatched: %+v", reminder)
		}
	}
}

func TestLateAndContradictoryResultsRetainBothSources(t *testing.T) {
	svc, now := newTestService()
	item := checklistItem(t, svc, "person-1001", "course-security")
	lateAt := item.DueAt.Add(2 * time.Hour)
	*now = lateAt.Add(time.Hour)
	late, err := svc.RecordResult(item.ConfirmationID, ResultRequest{
		Source:     "lms-primary",
		Outcome:    "passed",
		ReceivedAt: lateAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !late.Result.Late || late.Result.Applied {
		t.Fatalf("late result flags are wrong: %+v", late.Result)
	}

	contradictingAt := item.DueAt.Add(-time.Hour)
	contradicting, err := svc.RecordResult(item.ConfirmationID, ResultRequest{
		Source:     "manual-review",
		Outcome:    "failed",
		ReceivedAt: contradictingAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !contradicting.Contradictory || len(contradicting.ExistingSources) != 1 {
		t.Fatalf("contradiction was not retained: %+v", contradicting)
	}
	c, sources, err := svc.Confirmation(item.ConfirmationID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 {
		t.Fatalf("got %d result sources, want 2", len(sources))
	}
	if !c.Contested || c.ResultState != "contested" {
		t.Fatalf("confirmation result state was overwritten: %+v", c)
	}
}

func TestCancelledAndUnloadedConfirmationResultsAreAuditOnly(t *testing.T) {
	svc, _ := newTestService()
	item := checklistItem(t, svc, "person-1001", "course-security")
	if _, err := svc.Cancel(item.ConfirmationID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Unload(item.ConfirmationID); err != nil {
		t.Fatal(err)
	}
	recorded, err := svc.RecordResult(item.ConfirmationID, ResultRequest{
		Source:  "async-lms",
		Outcome: "passed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !recorded.AuditOnly || recorded.Result.Applied {
		t.Fatalf("cancelled confirmation result was applied: %+v", recorded)
	}
	c, _, err := svc.Confirmation(item.ConfirmationID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != StatusCancelled {
		t.Fatalf("cancelled confirmation status changed to %s", c.Status)
	}
	foundAudit := false
	for _, event := range svc.AuditEvents(item.ConfirmationID) {
		if event.Type == "training_result_received" && event.AuditOnly && event.Source == "async-lms" {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatal("audit-only result was not recorded in audit")
	}
}

func TestDeterministicIdentifiers(t *testing.T) {
	a, _ := newTestService()
	b, _ := newTestService()
	itemA := checklistItem(t, a, "person-1001", "course-security")
	itemB := checklistItem(t, b, "person-1001", "course-security")
	if itemA.ConfirmationID != itemB.ConfirmationID {
		t.Fatalf("confirmation ids differ: %s vs %s", itemA.ConfirmationID, itemB.ConfirmationID)
	}
	evA := addEvidenceFor(t, a, "person-1001", itemA, "same-reference")
	evB := addEvidenceFor(t, b, "person-1001", itemB, "same-reference")
	if evA.ID != evB.ID || evA.MockDigest != evB.MockDigest {
		t.Fatalf("mock evidence is not deterministic: %+v vs %+v", evA, evB)
	}
}
