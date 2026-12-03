package remediation

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(time.Second)
	return c.now
}

func newTestService(t *testing.T) (*Service, *fakeClock) {
	t.Helper()
	clock := newFakeClock()
	return NewServiceWithClock(clock), clock
}

func mustFinding(t *testing.T, svc *Service, page string, severity Severity, title string) Finding {
	t.Helper()
	finding, err := svc.AddFinding(Finding{Page: page, Severity: severity, WCAG: "1.1.1", Title: title})
	if err != nil {
		t.Fatalf("AddFinding: %v", err)
	}
	return finding
}

func mustPlan(t *testing.T, svc *Service, name string) *Plan {
	t.Helper()
	plan, err := svc.CreatePlan(CreatePlanInput{Name: name})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	return plan
}

func TestGroupFindingsByPageAndSeverity(t *testing.T) {
	svc, _ := newTestService(t)
	mustFinding(t, svc, "/home", SeverityMinor, "对比度低")
	mustFinding(t, svc, "/home", SeverityCritical, "图片缺 alt")
	mustFinding(t, svc, "/cart", SeverityMajor, "表单标签缺失")
	mustFinding(t, svc, "/home", SeverityCritical, "键盘陷阱")

	groups := svc.GroupedFindings()
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(groups))
	}
	if groups[0].Page != "/cart" || groups[0].Severity != SeverityMajor {
		t.Fatalf("unexpected first group: %+v", groups[0])
	}
	if groups[1].Page != "/home" || groups[1].Severity != SeverityCritical || len(groups[1].Findings) != 2 {
		t.Fatalf("unexpected home/critical group: %+v", groups[1])
	}
	if groups[2].Severity != SeverityMinor {
		t.Fatalf("unexpected last group: %+v", groups[2])
	}
}

func TestSharedFindingIndependentAcrossPlans(t *testing.T) {
	svc, _ := newTestService(t)
	finding := mustFinding(t, svc, "/home", SeverityCritical, "图片缺 alt")
	planA := mustPlan(t, svc, "计划A")
	planB := mustPlan(t, svc, "计划B")

	itemA, err := svc.AttachFinding(AttachFindingInput{
		PlanID: planA.ID, FindingID: finding.ID, RequiredSteps: 1, RequiredEvidence: 1,
	})
	if err != nil {
		t.Fatalf("attach A: %v", err)
	}
	itemB, err := svc.AttachFinding(AttachFindingInput{
		PlanID: planB.ID, FindingID: finding.ID, RequiredSteps: 2, RequiredEvidence: 2,
	})
	if err != nil {
		t.Fatalf("attach B: %v", err)
	}
	if itemA.ID == itemB.ID {
		t.Fatalf("plan items must be distinct entities")
	}

	completeItem(t, svc, planA.ID, itemA)

	gotA, err := svc.GetPlan(planA.ID)
	if err != nil {
		t.Fatalf("get plan A: %v", err)
	}
	gotB, err := svc.GetPlan(planB.ID)
	if err != nil {
		t.Fatalf("get plan B: %v", err)
	}
	if gotA.Items[0].Status != ItemDone {
		t.Fatalf("plan A item should be done, got %s", gotA.Items[0].Status)
	}
	if gotB.Items[0].Status != ItemOpen {
		t.Fatalf("plan B item must remain open when plan A completed, got %s", gotB.Items[0].Status)
	}
	if gotA.Items[0].Completion == gotB.Items[0].Completion {
		t.Fatal("completion conditions must be recorded independently")
	}

	if _, err := svc.ClosePlan(planA.ID, 0); err != nil {
		t.Fatalf("close plan A: %v", err)
	}
	gotB, _ = svc.GetPlan(planB.ID)
	if gotB.Status != PlanOpen {
		t.Fatalf("closing plan A must not affect plan B, got status %s", gotB.Status)
	}
	_, err = svc.ClosePlan(planB.ID, 0)
	if !errors.Is(err, ErrCloseBlocked) {
		t.Fatalf("plan B close should be blocked, got %v", err)
	}
}

func completeItem(t *testing.T, svc *Service, planID string, item *PlanItem) {
	t.Helper()
	for i := 0; i < item.Completion.RequiredSteps; i++ {
		step, err := svc.AddStep(planID, item.ID, fmt.Sprintf("修复步骤%d", i+1), "owner-a", 0)
		if err != nil {
			t.Fatalf("add step: %v", err)
		}
		if _, err := svc.UpdateStep(UpdateStepInput{
			PlanID: planID, ItemID: item.ID, StepID: step.ID,
			Description: step.Description, Owner: step.Owner, Done: true,
		}); err != nil {
			t.Fatalf("update step: %v", err)
		}
	}
	for i := 0; i < item.Completion.RequiredEvidence; i++ {
		if _, err := svc.AddEvidence(AddEvidenceInput{
			PlanID: planID, ItemID: item.ID,
			Kind: "screenshot", Reference: fmt.Sprintf("evidence-%s-%d", item.ID, i),
		}); err != nil {
			t.Fatalf("add evidence: %v", err)
		}
	}
	if _, err := svc.ReviewItem(ReviewInput{
		PlanID: planID, ItemID: item.ID, Reviewer: "qa", Passed: true, Comment: "通过",
	}); err != nil {
		t.Fatalf("review: %v", err)
	}
}

func TestReviewFailureBlocksCloseAndReopensItem(t *testing.T) {
	svc, _ := newTestService(t)
	finding := mustFinding(t, svc, "/home", SeverityCritical, "键盘陷阱")
	plan := mustPlan(t, svc, "计划C")
	item, err := svc.AttachFinding(AttachFindingInput{
		PlanID: plan.ID, FindingID: finding.ID, RequiredSteps: 1, RequiredEvidence: 1,
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}

	step, _ := svc.AddStep(plan.ID, item.ID, "修复焦点顺序", "dev", 0)
	_, _ = svc.UpdateStep(UpdateStepInput{
		PlanID: plan.ID, ItemID: item.ID, StepID: step.ID,
		Description: step.Description, Owner: step.Owner, Done: true,
	})
	evidence, _ := svc.AddEvidence(AddEvidenceInput{
		PlanID: plan.ID, ItemID: item.ID, Kind: "screenshot", Reference: "ev-1",
	})

	_, err = svc.ReviewItem(ReviewInput{
		PlanID: plan.ID, ItemID: item.ID, Reviewer: "qa", Passed: false, Comment: "焦点仍丢失",
	})
	if !errors.Is(err, ErrReviewFailed) {
		t.Fatalf("expected ErrReviewFailed, got %v", err)
	}
	got, _ := svc.GetPlan(plan.ID)
	if got.Items[0].Status != ItemOpen {
		t.Fatalf("failed review must restore remediation status, got %s", got.Items[0].Status)
	}
	if got.Status != PlanOpen {
		t.Fatalf("plan should revert to open after failed review, got %s", got.Status)
	}

	if _, err := svc.ClosePlan(plan.ID, 0); !errors.Is(err, ErrCloseBlocked) {
		t.Fatalf("close must be blocked after failed review, got %v", err)
	}

	// 重新提交证据并复核通过后才允许关闭。
	if _, err := svc.AddEvidence(AddEvidenceInput{
		PlanID: plan.ID, ItemID: item.ID, Kind: "screenshot", Reference: "ev-2",
	}); err != nil {
		t.Fatalf("re-add evidence: %v", err)
	}
	if _, err := svc.ReviewItem(ReviewInput{
		PlanID: plan.ID, ItemID: item.ID, Reviewer: "qa", Passed: true, Comment: "修复确认",
	}); err != nil {
		t.Fatalf("second review: %v", err)
	}
	closed, err := svc.ClosePlan(plan.ID, 0)
	if err != nil {
		t.Fatalf("close after passing review: %v", err)
	}
	if closed.Status != PlanClosed {
		t.Fatalf("expected closed, got %s", closed.Status)
	}

	history, _ := svc.History(plan.ID)
	kinds := map[HistoryKind]bool{}
	for _, event := range history {
		kinds[event.Kind] = true
	}
	for _, kind := range []HistoryKind{HistoryItemReopened, HistoryCloseBlocked, HistoryPlanClosed, HistoryReviewSubmitted} {
		if !kinds[kind] {
			t.Fatalf("history missing kind %s: %+v", kind, kinds)
		}
	}
	_ = evidence
}
