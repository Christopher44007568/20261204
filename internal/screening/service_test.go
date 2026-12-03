package screening

import (
	"errors"
	"testing"
	"time"
)

func newTestService(t *testing.T) (*Service, Clock) {
	t.Helper()
	clock, _ := fixedClock()
	svc := NewService(NewStore(), NewRegistry(), clock)
	return svc, clock
}

func TestPatchFieldRecomputesOnlyDependentRulesAndKeepsException(t *testing.T) {
	svc, clock := newTestService(t)
	svc.CreateApplication("app-1", passingApplication())

	exc := ManualException{
		ID: "exc-r6", RuleID: "R006", RuleVersion: 1,
		Approver: "reviewer", ApprovalSource: "风控委员会", ReferenceNo: "RC-9",
		GrantedAt: clock(), ExpiresAt: clock().Add(time.Hour), Status: ExceptionActive,
	}
	if _, err := svc.GrantException("app-1", exc); err != nil {
		t.Fatalf("grant exception: %v", err)
	}
	if _, err := svc.ReEvaluate("app-1", nil); err != nil {
		t.Fatal(err)
	}

	_, ev, err := svc.PatchFields("app-1", FieldPatch{CreditRating: ptr("C")})
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	if !contains(ev.Path.RecomputedRules, "R006") {
		t.Fatalf("R006 must recompute, got recompute=%v", ev.Path.RecomputedRules)
	}
	if contains(ev.Path.RecomputedRules, "R002") {
		t.Fatalf("R002 is independent of credit rating and must be reused")
	}
	if !contains(ev.Path.OverrideRules, "R006") {
		t.Fatalf("unaffected manual exception should still override: %+v", ev.Path)
	}

	_, ev, err = svc.PatchFields("app-1", FieldPatch{Region: ptr("south")})
	if err != nil {
		t.Fatalf("region patch: %v", err)
	}
	if !contains(ev.Path.RecomputedRules, "R002") || len(ev.Path.RecomputedRules) != 1 {
		t.Fatalf("region change should recompute only R002, got %v", ev.Path.RecomputedRules)
	}
	if !contains(ev.Path.OverrideRules, "R006") {
		t.Fatalf("R006 exception must survive an unrelated field edit: %+v", ev.Path)
	}
}

func TestRuleUpdateFlagsOldExceptionsForReverification(t *testing.T) {
	svc, clock := newTestService(t)
	svc.CreateApplication("app-1", failingApplication())
	exc := ManualException{
		ID: "exc-r2", RuleID: "R002", RuleVersion: 1,
		Approver: "boss", ApprovalSource: "管委会", ReferenceNo: "A-1",
		GrantedAt: clock(), ExpiresAt: clock().Add(48 * time.Hour), Status: ExceptionActive,
	}
	if _, err := svc.GrantException("app-1", exc); err != nil {
		t.Fatal(err)
	}

	updated := bumpRuleVersion(DefaultRules(), "R002", 2)
	flagged := svc.UpdateRules(updated)
	if flagged != 1 {
		t.Fatalf("expected 1 flagged exception, got %d", flagged)
	}

	ev, err := svc.ReEvaluate("app-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(ev.Path.FailedRules, "R002") {
		t.Fatal("stale exception must no longer override R002")
	}
	if !contains(ev.Path.StaleExceptions, "exc-r2") {
		t.Fatalf("stale exception not surfaced in path: %v", ev.Path.StaleExceptions)
	}

	reapproved, err := svc.ReapproveException("app-1", "exc-r2", "boss-2", "规则更新后复核通过", clock().Add(72*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if reapproved.RuleVersion != 2 || reapproved.Status != ExceptionActive {
		t.Fatalf("reapproval should bind to v2 and reactivate, got %+v", reapproved)
	}
	ev, _ = svc.ReEvaluate("app-1", nil)
	if !contains(ev.Path.OverrideRules, "R002") {
		t.Fatalf("reapproved exception should override again: %+v", ev.Path)
	}
}

func TestRegionSwitchKeepsUploadedMaterials(t *testing.T) {
	svc, _ := newTestService(t)
	svc.CreateApplication("app-1", passingApplication())
	mat := NewMaterial("mat-1", "business_license", "license.pdf", 10, "hash-1", time.Now().UTC())
	app, _, err := svc.UploadMaterial("app-1", mat, []byte("pdf-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if len(app.Fields.Materials) != 2 {
		t.Fatalf("expected 2 materials after upload, got %d", len(app.Fields.Materials))
	}

	app, _, err = svc.PatchFields("app-1", FieldPatch{Region: ptr("north")})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := app.Fields.Materials["business_license"]; !ok {
		t.Fatal("uploaded material disappeared after region switch")
	}
	if _, ok := app.Fields.Materials["project_plan"]; !ok {
		t.Fatal("pre-existing material disappeared after region switch")
	}
	if app.Fields.Region != "north" {
		t.Fatalf("region not updated: %s", app.Fields.Region)
	}
	blob, err := svc.Store().MaterialBlob("mat-1")
	if err != nil || string(blob) != "pdf-bytes" {
		t.Fatalf("material blob lost: %v %q", err, blob)
	}
}

func TestRepeatedScreeningMakesPriorRunsReadOnlyAndConfirmedRunLocked(t *testing.T) {
	svc, _ := newTestService(t)
	svc.CreateApplication("app-1", failingApplication())

	first, err := svc.RunScreening("app-1", "eligibility_screening", "req-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.RunScreening("app-1", "eligibility_screening", "req-2")
	if err != nil {
		t.Fatal(err)
	}

	storedFirst, _ := svc.Store().GetRun(first.ID)
	if storedFirst.Status != RunSupersededReadOnly {
		t.Fatalf("earlier run must become superseded read-only, got %s", storedFirst.Status)
	}
	if storedFirst.ContentHash != first.ContentHash {
		t.Fatal("superseded run content must stay immutable")
	}
	if second.Status != RunDraft {
		t.Fatalf("newest run stays draft, got %s", second.Status)
	}

	confirmed, err := svc.ConfirmScreening(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Status != RunConfirmed || confirmed.ConfirmedAt == nil {
		t.Fatalf("confirmation failed: %+v", confirmed)
	}

	third, err := svc.RunScreening("app-1", "eligibility_screening", "req-3")
	if err != nil {
		t.Fatal(err)
	}
	locked, _ := svc.Store().GetRun(second.ID)
	if locked.Status != RunConfirmed || locked.ContentHash != confirmed.ContentHash {
		t.Fatal("later run must not rewrite the confirmed conclusion")
	}
	if third.Status != RunDraft {
		t.Fatalf("later run should remain a separate draft, got %s", third.Status)
	}

	if _, err := svc.ConfirmScreening(first.ID); !errors.Is(err, ErrImmutable) {
		t.Fatalf("confirming superseded run must fail with ErrImmutable, got %v", err)
	}
}

func TestGrantExceptionRequiresSourceAndValidity(t *testing.T) {
	svc, clock := newTestService(t)
	svc.CreateApplication("app-1", failingApplication())
	base := func() ManualException {
		return ManualException{
			ID: "exc", RuleID: "R002", RuleVersion: 1, Approver: "a",
			ApprovalSource: "管委会", ReferenceNo: "x",
			GrantedAt: clock(), ExpiresAt: clock().Add(time.Hour), Status: ExceptionActive,
		}
	}

	noSource := base()
	noSource.ApprovalSource = ""
	if _, err := svc.GrantException("app-1", noSource); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing source should be invalid, got %v", err)
	}
	expired := base()
	expired.ExpiresAt = clock().Add(-time.Minute)
	if _, err := svc.GrantException("app-1", expired); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("past expiry should be invalid, got %v", err)
	}
}

func bumpRuleVersion(rules []Rule, ruleID string, version int) []Rule {
	out := make([]Rule, 0, len(rules))
	for _, rule := range rules {
		if rule.ID() != ruleID {
			out = append(out, rule)
			continue
		}
		out = append(out, versionedRule{Rule: rule, version: version})
	}
	return out
}

type versionedRule struct {
	Rule
	version int
}

func (v versionedRule) Version() int { return v.version }

func ptr[T any](v T) *T { return &v }
