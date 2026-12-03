package remediation

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// 领域错误，HTTP 层与客户端据此给出明确状态。
var (
	ErrNotFound        = errors.New("remediation: not found")
	ErrConflict        = errors.New("remediation: version conflict")
	ErrValidation      = errors.New("remediation: validation failed")
	ErrReviewFailed    = errors.New("remediation: review failed")
	ErrCloseBlocked    = errors.New("remediation: plan close blocked by failed review")
	ErrPlanClosed      = errors.New("remediation: plan already closed")
	ErrEvidenceMissing = errors.New("remediation: no active evidence")
)

// Clock 抽象时间来源，便于测试中控制时间顺序。
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// Service 是整改计划模块的内存服务，所有方法并发安全。
type Service struct {
	mu       sync.RWMutex
	clock    Clock
	plans    map[string]*Plan
	findings map[string]Finding
	idSeq    int
}

// NewService 创建服务。
func NewService() *Service {
	return &Service{
		clock:    systemClock{},
		plans:    map[string]*Plan{},
		findings: map[string]Finding{},
	}
}

// NewServiceWithClock 使用指定时钟创建服务（测试用）。
func NewServiceWithClock(clock Clock) *Service {
	return &Service{
		clock:    clock,
		plans:    map[string]*Plan{},
		findings: map[string]Finding{},
	}
}

func (s *Service) nextID(prefix string) string {
	s.idSeq++
	return fmt.Sprintf("%s-%d", prefix, s.idSeq)
}

func (s *Service) appendHistory(plan *Plan, kind HistoryKind, message string) {
	plan.History = append(plan.History, HistoryEvent{
		ID:      s.nextID("h"),
		PlanID:  plan.ID,
		Kind:    kind,
		Message: message,
		At:      s.clock.Now(),
	})
}

func (s *Service) getPlanLocked(id string) (*Plan, error) {
	plan, ok := s.plans[id]
	if !ok {
		return nil, fmt.Errorf("%w: plan %s", ErrNotFound, id)
	}
	return plan, nil
}

func (s *Service) requireOpenLocked(plan *Plan) error {
	if plan.Status == PlanClosed {
		return fmt.Errorf("%w: %s", ErrPlanClosed, plan.ID)
	}
	return nil
}

func (s *Service) findItemLocked(plan *Plan, itemID string) (*PlanItem, error) {
	for _, item := range plan.Items {
		if item.ID == itemID {
			return item, nil
		}
	}
	return nil, fmt.Errorf("%w: item %s", ErrNotFound, itemID)
}

// clonePlan 深拷贝计划快照，避免调用方在锁外修改内部状态。
func clonePlan(plan *Plan) *Plan {
	copied := *plan
	copied.Phases = append([]Severity(nil), plan.Phases...)
	copied.History = append([]HistoryEvent(nil), plan.History...)
	copied.Items = make([]*PlanItem, len(plan.Items))
	for i, item := range plan.Items {
		itemCopy := *item
		itemCopy.Steps = append([]Step(nil), item.Steps...)
		itemCopy.Evidence = append([]Evidence(nil), item.Evidence...)
		itemCopy.Reviews = append([]Review(nil), item.Reviews...)
		copied.Items[i] = &itemCopy
	}
	return &copied
}

// AddFinding 登记一条审查发现。
func (s *Service) AddFinding(finding Finding) (Finding, error) {
	if finding.Page == "" || finding.Title == "" || !ValidSeverity(finding.Severity) {
		return Finding{}, fmt.Errorf("%w: finding requires page, title and valid severity", ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if finding.ID == "" {
		finding.ID = s.nextID("f")
	}
	if finding.CreatedAt.IsZero() {
		finding.CreatedAt = s.clock.Now()
	}
	s.findings[finding.ID] = finding
	return finding, nil
}

// ListFindings 返回全部审查发现（按创建时间排序）。
func (s *Service) ListFindings() []Finding {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Finding, 0, len(s.findings))
	for _, finding := range s.findings {
		out = append(out, finding)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// GroupedFindings 返回按页面与严重程度分组的审查发现。
func (s *Service) GroupedFindings() []FindingsGroup {
	return GroupFindings(s.ListFindings())
}
