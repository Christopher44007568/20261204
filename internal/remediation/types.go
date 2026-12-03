package remediation

import "time"

// Severity 是审查发现的无障碍问题严重程度。
type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityMajor    Severity = "major"
	SeverityMinor    Severity = "minor"
)

// ValidSeverity 判断严重程度是否合法。
func ValidSeverity(s Severity) bool {
	switch s {
	case SeverityCritical, SeverityMajor, SeverityMinor:
		return true
	default:
		return false
	}
}

// ItemStatus 是单个计划中某条问题（计划项）的整改状态。
type ItemStatus string

const (
	// ItemOpen 待整改：尚未提交复核证据。
	ItemOpen ItemStatus = "open"
	// ItemPendingReview 待复核：已提交证据，等待复核。
	ItemPendingReview ItemStatus = "pending_review"
	// ItemDone 已完成：复核通过，完成条件满足。
	ItemDone ItemStatus = "done"
)

// PlanStatus 是整改计划整体状态。
type PlanStatus string

const (
	// PlanOpen 整改中。
	PlanOpen PlanStatus = "open"
	// PlanReviewing 全部计划项已完成并提交关闭，等待阶段复核。
	PlanReviewing PlanStatus = "reviewing"
	// PlanClosed 已关闭。
	PlanClosed PlanStatus = "closed"
)

// HistoryKind 标识历史事件的类型。
type HistoryKind string

const (
	HistoryCreated         HistoryKind = "created"
	HistoryItemAttached    HistoryKind = "item_attached"
	HistoryStepUpdated     HistoryKind = "step_updated"
	HistoryEvidenceAdded   HistoryKind = "evidence_added"
	HistoryReviewSubmitted HistoryKind = "review_submitted"
	HistoryItemDone        HistoryKind = "item_done"
	HistoryItemReopened    HistoryKind = "item_reopened"
	HistoryPhaseAdvanced   HistoryKind = "phase_advanced"
	HistoryCloseBlocked    HistoryKind = "close_blocked"
	HistoryPlanClosed      HistoryKind = "plan_closed"
	HistoryReverted        HistoryKind = "reverted_to_open"
	HistoryEvidenceRemoved HistoryKind = "evidence_removed"
)

// Finding 是一次无障碍审查发现的问题。
type Finding struct {
	ID        string    `json:"id"`
	Page      string    `json:"page"`
	Severity  Severity  `json:"severity"`
	WCAG      string    `json:"wcag"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
}

// Step 是修复步骤。
type Step struct {
	ID          string    `json:"id"`
	Description string    `json:"description"`
	Owner       string    `json:"owner"`
	Done        bool      `json:"done"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Evidence 是复核证据。证据删除采用软删除，历史中保留痕迹。
type Evidence struct {
	ID        string     `json:"id"`
	ItemID    string     `json:"itemId"`
	PlanID    string     `json:"planId"`
	Kind      string     `json:"kind"`
	Reference string     `json:"reference"`
	CreatedAt time.Time  `json:"createdAt"`
	DeletedAt *time.Time `json:"deletedAt,omitempty"`
}

// Review 是一次复核记录。
type Review struct {
	ID        string    `json:"id"`
	ItemID    string    `json:"itemId"`
	PlanID    string    `json:"planId"`
	Reviewer  string    `json:"reviewer"`
	Passed    bool      `json:"passed"`
	Comment   string    `json:"comment"`
	CreatedAt time.Time `json:"createdAt"`
}

// Completion 是某个计划对某条问题独立记录的完成条件。
// 同一问题被多个计划引用时，每个计划各自持有一份。
type Completion struct {
	RequiredSteps    int `json:"requiredSteps"`
	RequiredEvidence int `json:"requiredEvidence"`
}

// PlanItem 是计划与问题的关联实体，状态按“计划 × 问题”独立维护。
type PlanItem struct {
	ID         string     `json:"id"`
	PlanID     string     `json:"planId"`
	FindingID  string     `json:"findingId"`
	Status     ItemStatus `json:"status"`
	Steps      []Step     `json:"steps"`
	Evidence   []Evidence `json:"evidence"`
	Reviews    []Review   `json:"reviews"`
	Completion Completion `json:"completion"`
	ReviewedAt *time.Time `json:"reviewedAt,omitempty"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

// HistoryEvent 是只追加的历史事件。
type HistoryEvent struct {
	ID      string      `json:"id"`
	PlanID  string      `json:"planId"`
	Kind    HistoryKind `json:"kind"`
	Message string      `json:"message"`
	At      time.Time   `json:"at"`
}

// Plan 是无障碍整改计划。
type Plan struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Phases       []Severity     `json:"phases"`
	CurrentPhase int            `json:"currentPhase"`
	Status       PlanStatus     `json:"status"`
	Items        []*PlanItem    `json:"items"`
	History      []HistoryEvent `json:"history"`
	Version      int            `json:"version"`
	CreatedAt    time.Time      `json:"createdAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
}

// FindingsGroup 按页面和严重程度分组的审查发现。
type FindingsGroup struct {
	Page     string    `json:"page"`
	Severity Severity  `json:"severity"`
	Findings []Finding `json:"findings"`
}

// GroupFindings 按页面、再按严重程度分组，组内按创建时间排序。
func GroupFindings(findings []Finding) []FindingsGroup {
	order := map[Severity]int{
		SeverityCritical: 0,
		SeverityMajor:    1,
		SeverityMinor:    2,
	}
	type key struct {
		page string
		sev  Severity
	}
	indices := map[key]int{}
	var groups []FindingsGroup
	for _, finding := range findings {
		k := key{finding.Page, finding.Severity}
		idx, ok := indices[k]
		if !ok {
			idx = len(groups)
			indices[k] = idx
			groups = append(groups, FindingsGroup{Page: finding.Page, Severity: finding.Severity})
		}
		groups[idx].Findings = append(groups[idx].Findings, finding)
	}
	for i := range groups {
		group := groups[i].Findings
		for j := 1; j < len(group); j++ {
			for k := j; k > 0 && group[k].CreatedAt.Before(group[k-1].CreatedAt); k-- {
				group[k-1], group[k] = group[k], group[k-1]
			}
		}
		groups[i].Findings = group
	}
	for i := 1; i < len(groups); i++ {
		for j := i; j > 0; j-- {
			cur, prev := groups[j], groups[j-1]
			if cur.Page < prev.Page ||
				(cur.Page == prev.Page && order[cur.Severity] < order[prev.Severity]) {
				groups[j-1], groups[j] = cur, prev
			} else {
				break
			}
		}
	}
	return groups
}
