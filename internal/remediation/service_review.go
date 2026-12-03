package remediation

import "fmt"

func activeEvidence(item *PlanItem) int {
	count := 0
	for _, evidence := range item.Evidence {
		if evidence.DeletedAt == nil {
			count++
		}
	}
	return count
}

func doneSteps(item *PlanItem) int {
	count := 0
	for _, step := range item.Steps {
		if step.Done {
			count++
		}
	}
	return count
}

// ReviewInput 复核单个计划项。
type ReviewInput struct {
	PlanID          string
	ItemID          string
	Reviewer        string
	Passed          bool
	Comment         string
	ExpectedVersion int
}

// ReviewItem 对计划项执行复核。
// 通过：满足该计划独立记录的完成条件后置为 done。
// 失败：记录复核意见并把计划项恢复为整改中（open），同时阻止计划关闭。
func (s *Service) ReviewItem(input ReviewInput) (*PlanItem, error) {
	if input.Reviewer == "" {
		return nil, fmt.Errorf("%w: reviewer is required", ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reviewItemLocked(input)
}

func (s *Service) reviewItemLocked(input ReviewInput) (*PlanItem, error) {
	plan, err := s.getPlanLocked(input.PlanID)
	if err != nil {
		return nil, err
	}
	if err := s.requireOpenLocked(plan); err != nil {
		return nil, err
	}
	if input.ExpectedVersion != 0 && input.ExpectedVersion != plan.Version {
		return nil, fmt.Errorf("%w: expected %d got %d", ErrConflict, input.ExpectedVersion, plan.Version)
	}
	item, err := s.findItemLocked(plan, input.ItemID)
	if err != nil {
		return nil, err
	}
	if item.Status != ItemPendingReview &&
		!(item.Status == ItemOpen && item.Completion.RequiredEvidence == 0) {
		return nil, fmt.Errorf("%w: item %s is not awaiting review (status=%s)", ErrValidation, item.ID, item.Status)
	}
	now := s.clock.Now()
	review := Review{
		ID:        s.nextID("r"),
		ItemID:    item.ID,
		PlanID:    plan.ID,
		Reviewer:  input.Reviewer,
		Passed:    input.Passed,
		Comment:   input.Comment,
		CreatedAt: now,
	}
	item.Reviews = append(item.Reviews, review)
	s.appendHistory(plan, HistoryReviewSubmitted,
		fmt.Sprintf("计划项 %s 复核 %s：%s", item.ID, map[bool]string{true: "通过", false: "失败"}[input.Passed], input.Comment))

	if !input.Passed {
		previous := item.Status
		item.Status = ItemOpen
		item.ReviewedAt = nil
		item.UpdatedAt = now
		s.touch(plan, now)
		s.appendHistory(plan, HistoryItemReopened,
			fmt.Sprintf("复核失败，计划项 %s 恢复整改状态（%s → %s）", item.ID, previous, ItemOpen))
		if plan.Status == PlanReviewing {
			plan.Status = PlanOpen
			s.appendHistory(plan, HistoryReverted, "阶段复核失败，计划从待复核恢复为整改中")
		}
		itemCopy := *item
		return &itemCopy, ErrReviewFailed
	}

	if doneSteps(item) < item.Completion.RequiredSteps {
		item.Status = ItemOpen
		item.UpdatedAt = now
		s.touch(plan, now)
		s.appendHistory(plan, HistoryItemReopened,
			fmt.Sprintf("计划项 %s 已完成步骤数 %d 未达要求 %d，恢复整改", item.ID, doneSteps(item), item.Completion.RequiredSteps))
		itemCopy := *item
		return &itemCopy, fmt.Errorf("%w: %s: insufficient completed steps", ErrReviewFailed, item.ID)
	}
	if activeEvidence(item) < item.Completion.RequiredEvidence {
		item.Status = ItemOpen
		item.UpdatedAt = now
		s.touch(plan, now)
		s.appendHistory(plan, HistoryItemReopened,
			fmt.Sprintf("计划项 %s 有效证据数 %d 未达要求 %d，恢复整改", item.ID, activeEvidence(item), item.Completion.RequiredEvidence))
		itemCopy := *item
		return &itemCopy, fmt.Errorf("%w: %s: insufficient evidence", ErrReviewFailed, item.ID)
	}
	item.Status = ItemDone
	item.ReviewedAt = &now
	item.UpdatedAt = now
	s.touch(plan, now)
	s.appendHistory(plan, HistoryItemDone, fmt.Sprintf("计划项 %s 复核通过并完成", item.ID))
	itemCopy := *item
	return &itemCopy, nil
}

// PhaseReview 对当前阶段（按严重程度）所有待复核计划项批量复核。
// 任一计划项复核失败都会返回错误，并把计划恢复为整改中。
func (s *Service) PhaseReview(planID, reviewer string, results map[string]bool, expectedVersion int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, err := s.getPlanLocked(planID)
	if err != nil {
		return err
	}
	if err := s.requireOpenLocked(plan); err != nil {
		return err
	}
	if expectedVersion != 0 && expectedVersion != plan.Version {
		return fmt.Errorf("%w: expected %d got %d", ErrConflict, expectedVersion, plan.Version)
	}
	severity := plan.Phases[plan.CurrentPhase]
	plan.Status = PlanReviewing

	var firstErr error
	for _, item := range s.phaseItems(plan, severity) {
		passed, ok := results[item.ID]
		if !ok {
			passed = true
		}
		if _, err := s.reviewItemLocked(ReviewInput{
			PlanID:          planID,
			ItemID:          item.ID,
			Reviewer:        reviewer,
			Passed:          passed,
			Comment:         fmt.Sprintf("阶段 %s 复核", severity),
			ExpectedVersion: 0,
		}); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *Service) phaseItems(plan *Plan, severity Severity) []*PlanItem {
	var items []*PlanItem
	for _, item := range plan.Items {
		finding, ok := s.findings[item.FindingID]
		if ok && finding.Severity == severity && item.Status != ItemDone {
			items = append(items, item)
		}
	}
	return items
}

// AdvancePhase 在当前阶段所有计划项完成后推进到下一阶段。
func (s *Service) AdvancePhase(planID string, expectedVersion int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, err := s.getPlanLocked(planID)
	if err != nil {
		return err
	}
	if expectedVersion != 0 && expectedVersion != plan.Version {
		return fmt.Errorf("%w: expected %d got %d", ErrConflict, expectedVersion, plan.Version)
	}
	if plan.CurrentPhase >= len(plan.Phases)-1 {
		return fmt.Errorf("%w: plan %s already at final phase", ErrValidation, plan.ID)
	}
	severity := plan.Phases[plan.CurrentPhase]
	for _, item := range plan.Items {
		finding, ok := s.findings[item.FindingID]
		if ok && finding.Severity == severity && item.Status != ItemDone {
			return fmt.Errorf("%w: phase %s has unfinished item %s", ErrValidation, severity, item.ID)
		}
	}
	now := s.clock.Now()
	plan.CurrentPhase++
	plan.Status = PlanOpen
	s.touch(plan, now)
	s.appendHistory(plan, HistoryPhaseAdvanced, fmt.Sprintf("阶段推进到 %s", plan.Phases[plan.CurrentPhase]))
	return nil
}

// ClosePlan 关闭计划。存在未完成计划项（含复核失败退回的项）时阻止关闭。
func (s *Service) ClosePlan(planID string, expectedVersion int) (*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, err := s.getPlanLocked(planID)
	if err != nil {
		return nil, err
	}
	if plan.Status == PlanClosed {
		return nil, fmt.Errorf("%w: %s", ErrPlanClosed, plan.ID)
	}
	if expectedVersion != 0 && expectedVersion != plan.Version {
		return nil, fmt.Errorf("%w: expected %d got %d", ErrConflict, expectedVersion, plan.Version)
	}
	for _, item := range plan.Items {
		if item.Status != ItemDone {
			s.appendHistory(plan, HistoryCloseBlocked,
				fmt.Sprintf("计划关闭被阻止：计划项 %s 状态为 %s", item.ID, item.Status))
			plan.Status = PlanReviewing
			plan.Version++
			plan.UpdatedAt = s.clock.Now()
			return clonePlan(plan), fmt.Errorf("%w: item %s not done", ErrCloseBlocked, item.ID)
		}
	}
	if len(plan.Items) == 0 {
		s.appendHistory(plan, HistoryCloseBlocked, "计划关闭被阻止：计划不包含任何整改项")
		return clonePlan(plan), fmt.Errorf("%w: plan has no items", ErrCloseBlocked)
	}
	now := s.clock.Now()
	plan.Status = PlanClosed
	s.touch(plan, now)
	s.appendHistory(plan, HistoryPlanClosed, "整改计划关闭")
	return clonePlan(plan), nil
}

// History 返回计划的只追加历史（含证据删除、复核失败等全部痕迹）。
func (s *Service) History(planID string) ([]HistoryEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	plan, err := s.getPlanLocked(planID)
	if err != nil {
		return nil, err
	}
	return append([]HistoryEvent(nil), plan.History...), nil
}
