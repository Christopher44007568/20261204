package remediation

import (
	"fmt"
)

// CreatePlanInput 创建计划的参数。
type CreatePlanInput struct {
	Name   string
	Phases []Severity
}

// CreatePlan 新增无障碍整改计划，阶段默认按严重程度 critical → major → minor 推进。
func (s *Service) CreatePlan(input CreatePlanInput) (*Plan, error) {
	if input.Name == "" {
		return nil, fmt.Errorf("%w: plan name is required", ErrValidation)
	}
	phases := input.Phases
	if len(phases) == 0 {
		phases = []Severity{SeverityCritical, SeverityMajor, SeverityMinor}
	}
	for _, phase := range phases {
		if !ValidSeverity(phase) {
			return nil, fmt.Errorf("%w: invalid phase severity %q", ErrValidation, phase)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	plan := &Plan{
		ID:           s.nextID("p"),
		Name:         input.Name,
		Phases:       append([]Severity(nil), phases...),
		CurrentPhase: 0,
		Status:       PlanOpen,
		Items:        nil,
		History:      nil,
		Version:      1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.appendHistory(plan, HistoryCreated, fmt.Sprintf("创建整改计划 %q，阶段数 %d", plan.Name, len(phases)))
	s.plans[plan.ID] = plan
	return clonePlan(plan), nil
}

// GetPlan 返回计划快照，带版本号用于乐观并发。
func (s *Service) GetPlan(id string) (*Plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	plan, err := s.getPlanLocked(id)
	if err != nil {
		return nil, err
	}
	return clonePlan(plan), nil
}

// ListPlans 返回全部计划快照。
func (s *Service) ListPlans() []*Plan {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Plan, 0, len(s.plans))
	for _, plan := range s.plans {
		out = append(out, clonePlan(plan))
	}
	return out
}

// AttachFindingInput 将问题纳入计划时独立记录该计划的完成条件。
type AttachFindingInput struct {
	PlanID           string
	FindingID        string
	RequiredSteps    int
	RequiredEvidence int
	ExpectedVersion  int
}

// AttachFinding 把一条审查发现引用到计划中。
// 同一问题可被多个计划引用，每个计划生成独立的 PlanItem 与完成条件。
func (s *Service) AttachFinding(input AttachFindingInput) (*PlanItem, error) {
	if input.RequiredSteps < 0 || input.RequiredEvidence < 0 {
		return nil, fmt.Errorf("%w: completion requirements must be non-negative", ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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
	finding, ok := s.findings[input.FindingID]
	if !ok {
		return nil, fmt.Errorf("%w: finding %s", ErrNotFound, input.FindingID)
	}
	for _, item := range plan.Items {
		if item.FindingID == input.FindingID {
			return nil, fmt.Errorf("%w: finding %s already attached to plan %s", ErrValidation, input.FindingID, plan.ID)
		}
	}
	now := s.clock.Now()
	item := &PlanItem{
		ID:        s.nextID("i"),
		PlanID:    plan.ID,
		FindingID: input.FindingID,
		Status:    ItemOpen,
		Steps:     nil,
		Evidence:  nil,
		Reviews:   nil,
		Completion: Completion{
			RequiredSteps:    input.RequiredSteps,
			RequiredEvidence: input.RequiredEvidence,
		},
		UpdatedAt: now,
	}
	plan.Items = append(plan.Items, item)
	plan.Version++
	plan.UpdatedAt = now
	s.appendHistory(plan, HistoryItemAttached,
		fmt.Sprintf("问题 %s（%s/%s）纳入计划，计划项 %s，完成条件：%d 步骤、%d 证据",
			finding.ID, finding.Page, finding.Severity, item.ID,
			item.Completion.RequiredSteps, item.Completion.RequiredEvidence))
	itemCopy := *item
	return &itemCopy, nil
}
