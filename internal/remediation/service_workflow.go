package remediation

import (
	"fmt"
	"time"
)

// UpdateStepInput 更新修复步骤。
type UpdateStepInput struct {
	PlanID          string
	ItemID          string
	StepID          string
	Description     string
	Owner           string
	Done            bool
	ExpectedVersion int
}

// AddStep 为计划项新增修复步骤。
func (s *Service) AddStep(planID, itemID, description, owner string, expectedVersion int) (*Step, error) {
	if description == "" {
		return nil, fmt.Errorf("%w: step description is required", ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, item, err := s.loadItem(planID, itemID, expectedVersion)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	step := Step{ID: s.nextID("s"), Description: description, Owner: owner, Done: false, UpdatedAt: now}
	item.Steps = append(item.Steps, step)
	item.UpdatedAt = now
	s.touch(plan, now)
	s.appendHistory(plan, HistoryStepUpdated, fmt.Sprintf("计划项 %s 新增修复步骤 %s", item.ID, step.ID))
	stepCopy := step
	return &stepCopy, nil
}

// UpdateStep 更新修复步骤内容或完成标记。
func (s *Service) UpdateStep(input UpdateStepInput) (*Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, item, err := s.loadItem(input.PlanID, input.ItemID, input.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	for idx := range item.Steps {
		if item.Steps[idx].ID == input.StepID {
			item.Steps[idx].Description = input.Description
			item.Steps[idx].Owner = input.Owner
			item.Steps[idx].Done = input.Done
			item.Steps[idx].UpdatedAt = now
			item.UpdatedAt = now
			s.touch(plan, now)
			s.appendHistory(plan, HistoryStepUpdated, fmt.Sprintf("计划项 %s 更新步骤 %s（完成=%v）", item.ID, input.StepID, input.Done))
			stepCopy := item.Steps[idx]
			return &stepCopy, nil
		}
	}
	return nil, fmt.Errorf("%w: step %s", ErrNotFound, input.StepID)
}

// AddEvidenceInput 提交复核证据。
type AddEvidenceInput struct {
	PlanID          string
	ItemID          string
	Kind            string
	Reference       string
	ExpectedVersion int
}

// AddEvidence 提交证据并将计划项置为待复核。
func (s *Service) AddEvidence(input AddEvidenceInput) (*Evidence, error) {
	if input.Kind == "" || input.Reference == "" {
		return nil, fmt.Errorf("%w: evidence kind and reference are required", ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, item, err := s.loadItem(input.PlanID, input.ItemID, input.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	evidence := Evidence{
		ID:        s.nextID("e"),
		ItemID:    item.ID,
		PlanID:    plan.ID,
		Kind:      input.Kind,
		Reference: input.Reference,
		CreatedAt: now,
	}
	item.Evidence = append(item.Evidence, evidence)
	previous := item.Status
	item.Status = ItemPendingReview
	item.UpdatedAt = now
	s.touch(plan, now)
	s.appendHistory(plan, HistoryEvidenceAdded,
		fmt.Sprintf("计划项 %s 提交证据 %s，状态 %s → %s", item.ID, evidence.ID, previous, ItemPendingReview))
	evidenceCopy := evidence
	return &evidenceCopy, nil
}

func (s *Service) loadItem(planID, itemID string, expectedVersion int) (*Plan, *PlanItem, error) {
	plan, err := s.getPlanLocked(planID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.requireOpenLocked(plan); err != nil {
		return nil, nil, err
	}
	if expectedVersion != 0 && expectedVersion != plan.Version {
		return nil, nil, fmt.Errorf("%w: expected %d got %d", ErrConflict, expectedVersion, plan.Version)
	}
	item, err := s.findItemLocked(plan, itemID)
	if err != nil {
		return nil, nil, err
	}
	return plan, item, nil
}

func (s *Service) touch(plan *Plan, now time.Time) {
	plan.Version++
	plan.UpdatedAt = now
}
