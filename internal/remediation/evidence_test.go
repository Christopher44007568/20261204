package remediation

import (
	"errors"
	"testing"
)

func TestRemoveEvidenceCascadesAcrossPlansAndKeepsHistory(t *testing.T) {
	svc, _ := newTestService(t)
	finding := mustFinding(t, svc, "/home", SeverityCritical, "缺少跳过导航链接")
	planA := mustPlan(t, svc, "计划A")
	planB := mustPlan(t, svc, "计划B")
	itemA, _ := svc.AttachFinding(AttachFindingInput{
		PlanID: planA.ID, FindingID: finding.ID, RequiredSteps: 1, RequiredEvidence: 1,
	})
	itemB, _ := svc.AttachFinding(AttachFindingInput{
		PlanID: planB.ID, FindingID: finding.ID, RequiredSteps: 1, RequiredEvidence: 1,
	})
	completeItem(t, svc, planA.ID, itemA)
	completeItem(t, svc, planB.ID, itemB)

	gotA0, _ := svc.GetPlan(planA.ID)
	evidenceID := gotA0.Items[0].Evidence[0].ID
	affected, err := svc.RemoveEvidence(evidenceID, 0)
	if err != nil {
		t.Fatalf("remove evidence: %v", err)
	}
	if len(affected) != 1 {
		t.Fatalf("evidence belongs to one item; expected 1 affected, got %d", len(affected))
	}

	// 同引用证据在两个计划中分别存在，按引用失效时级联到全部依赖项。
	ref := "shared-attachment"
	if _, err := svc.AddEvidence(AddEvidenceInput{
		PlanID: planA.ID, ItemID: itemA.ID, Kind: "report", Reference: ref,
	}); err != nil {
		t.Fatalf("add evidence A: %v", err)
	}
	if _, err := svc.AddEvidence(AddEvidenceInput{
		PlanID: planB.ID, ItemID: itemB.ID, Kind: "report", Reference: ref,
	}); err != nil {
		t.Fatalf("add evidence B: %v", err)
	}
	// itemB 在第一次删除后已为待复核；itemA 复核通过后为 done，再次提交证据变 pending。
	if _, err := svc.ReviewItem(ReviewInput{
		PlanID: planA.ID, ItemID: itemA.ID, Reviewer: "qa", Passed: true, Comment: "再确认",
	}); err != nil {
		t.Fatalf("review A: %v", err)
	}

	affectedRef, err := svc.RemoveEvidenceByReference(ref)
	if err != nil {
		t.Fatalf("remove by reference: %v", err)
	}
	if len(affectedRef) != 2 {
		t.Fatalf("expected both plan items affected, got %d", len(affectedRef))
	}
	gotA, _ := svc.GetPlan(planA.ID)
	gotB, _ := svc.GetPlan(planB.ID)
	if gotA.Items[0].Status != ItemPendingReview || gotB.Items[0].Status != ItemPendingReview {
		t.Fatalf("both items must be pending_review, got A=%s B=%s",
			gotA.Items[0].Status, gotB.Items[0].Status)
	}

	// 证据软删除，记录仍保留；两个计划的历史都保留删除事件。
	var foundSoftDeleted bool
	for _, evidence := range gotA.Items[0].Evidence {
		if evidence.Reference == ref && evidence.DeletedAt != nil {
			foundSoftDeleted = true
		}
	}
	if !foundSoftDeleted {
		t.Fatal("deleted evidence record must be retained with DeletedAt set")
	}
	historyA, _ := svc.History(planA.ID)
	historyB, _ := svc.History(planB.ID)
	if !historyHasKind(historyA, HistoryEvidenceRemoved) || !historyHasKind(historyB, HistoryEvidenceRemoved) {
		t.Fatal("both plans must retain evidence removal history")
	}
	if !historyHasKind(historyA, HistoryItemDone) {
		t.Fatal("original plan history (prior completion) must be preserved")
	}

	// 删除后关闭应被阻止。
	if _, err := svc.ClosePlan(planA.ID, 0); !errors.Is(err, ErrCloseBlocked) {
		t.Fatalf("close must be blocked while pending review, got %v", err)
	}
}

func historyHasKind(history []HistoryEvent, kind HistoryKind) bool {
	for _, event := range history {
		if event.Kind == kind {
			return true
		}
	}
	return false
}

func TestPhaseReviewAndStageAdvancement(t *testing.T) {
	svc, _ := newTestService(t)
	criticalFinding := mustFinding(t, svc, "/home", SeverityCritical, "严重问题")
	majorFinding := mustFinding(t, svc, "/home", SeverityMajor, "主要问题")
	plan := mustPlan(t, svc, "分阶段计划")
	criticalItem, _ := svc.AttachFinding(AttachFindingInput{
		PlanID: plan.ID, FindingID: criticalFinding.ID, RequiredSteps: 1, RequiredEvidence: 1,
	})
	majorItem, _ := svc.AttachFinding(AttachFindingInput{
		PlanID: plan.ID, FindingID: majorFinding.ID, RequiredSteps: 1, RequiredEvidence: 1,
	})

	// 未完成 critical 阶段前不能推进。
	if err := svc.AdvancePhase(plan.ID, 0); !errors.Is(err, ErrValidation) {
		t.Fatalf("advance before completion should fail, got %v", err)
	}

	prepareItem(t, svc, plan.ID, criticalItem)
	prepareItem(t, svc, plan.ID, majorItem)
	if err := svc.PhaseReview(plan.ID, "qa", map[string]bool{criticalItem.ID: true}, 0); err != nil {
		t.Fatalf("phase review critical: %v", err)
	}
	got, _ := svc.GetPlan(plan.ID)
	if got.Items[0].Status != ItemDone {
		t.Fatalf("critical item should be done, got %s", got.Items[0].Status)
	}
	if err := svc.AdvancePhase(plan.ID, 0); err != nil {
		t.Fatalf("advance to major: %v", err)
	}
	got, _ = svc.GetPlan(plan.ID)
	if got.CurrentPhase != 1 || got.Phases[got.CurrentPhase] != SeverityMajor {
		t.Fatalf("expected phase 1/major, got %d/%s", got.CurrentPhase, got.Phases[got.CurrentPhase])
	}

	// major 阶段复核失败：计划恢复整改，无法关闭。
	if err := svc.PhaseReview(plan.ID, "qa", map[string]bool{majorItem.ID: false}, 0); !errors.Is(err, ErrReviewFailed) {
		t.Fatalf("expected review failure, got %v", err)
	}
	got, _ = svc.GetPlan(plan.ID)
	if got.Status != PlanOpen || got.Items[1].Status != ItemOpen {
		t.Fatalf("failed phase review must revert plan and item, got status=%s item=%s",
			got.Status, got.Items[1].Status)
	}
}

func prepareItem(t *testing.T, svc *Service, planID string, item *PlanItem) {
	t.Helper()
	step, err := svc.AddStep(planID, item.ID, "修复", "dev", 0)
	if err != nil {
		t.Fatalf("add step: %v", err)
	}
	if _, err := svc.UpdateStep(UpdateStepInput{
		PlanID: planID, ItemID: item.ID, StepID: step.ID,
		Description: step.Description, Owner: step.Owner, Done: true,
	}); err != nil {
		t.Fatalf("update step: %v", err)
	}
	if _, err := svc.AddEvidence(AddEvidenceInput{
		PlanID: planID, ItemID: item.ID, Kind: "screenshot", Reference: "ev-" + item.ID,
	}); err != nil {
		t.Fatalf("add evidence: %v", err)
	}
}

func TestOptimisticVersionConflict(t *testing.T) {
	svc, _ := newTestService(t)
	finding := mustFinding(t, svc, "/home", SeverityMinor, "小问题")
	plan := mustPlan(t, svc, "并发计划")
	item, _ := svc.AttachFinding(AttachFindingInput{
		PlanID: plan.ID, FindingID: finding.ID, ExpectedVersion: plan.Version,
	})
	stale := plan.Version

	if _, err := svc.AddStep(plan.ID, item.ID, "先到的修改", "dev", 0); err != nil {
		t.Fatalf("first write: %v", err)
	}
	_, err := svc.AddStep(plan.ID, item.ID, "迟到的修改", "dev", stale)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version must conflict, got %v", err)
	}
}
