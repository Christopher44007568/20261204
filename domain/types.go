package domain

import "time"

// ActivityState 监管检查活动的生命周期状态。
type ActivityState string

const (
	ActivityOpen          ActivityState = "open"           // 进行中
	ActivityPendingReview ActivityState = "pending_review" // 待复核
	ActivityClosed        ActivityState = "closed"         // 已关闭
)

func (s ActivityState) Label() string {
	switch s {
	case ActivityOpen:
		return "进行中"
	case ActivityPendingReview:
		return "待复核"
	case ActivityClosed:
		return "已关闭"
	default:
		return string(s)
	}
}

// TaskState 整改任务的生命周期状态。
type TaskState string

const (
	TaskOpen             TaskState = "open"              // 待整改
	TaskAwaitingEvidence TaskState = "awaiting_evidence" // 待补证
	TaskPendingReview    TaskState = "pending_review"    // 待复核
	TaskPassed           TaskState = "passed"            // 复核通过
)

func (s TaskState) Label() string {
	switch s {
	case TaskOpen:
		return "待整改"
	case TaskAwaitingEvidence:
		return "待补证"
	case TaskPendingReview:
		return "待复核"
	case TaskPassed:
		return "复核通过"
	default:
		return string(s)
	}
}

// Inspection 一次监管检查。一个检查可拆分为多个整改活动。
type Inspection struct {
	ID        string
	Regulator string
	Subject   string
	OpenedAt  time.Time
	Metadata  map[string]string
}

// Finding 检查发现，整改活动由发现拆分而来。
type Finding struct {
	ID           string
	InspectionID string
	Title        string
	Description  string
	Severity     string
}

// Activity 整改活动，关闭依赖全部整改项通过与复核证据。
type Activity struct {
	ID             string
	InspectionID   string
	FindingID      string
	Title          string
	State          ActivityState
	TaskIDs        []string
	ReviewEvidence []Evidence
	History        []HistoryEntry
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Task 整改任务，关联责任人、期限与证据。
type Task struct {
	ID          string
	ActivityID  string
	Title       string
	Owner       string
	DueDate     time.Time
	State       TaskState
	EvidenceIDs []string
	ReopenCount int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Evidence 整改/复核证据，可被多个任务引用；过期只影响引用它的任务。
type Evidence struct {
	ID         string
	Kind       string
	FileRef    string
	ExpiresAt  time.Time
	UploadedAt time.Time
	Metadata   map[string]string
}

// ExpiredAt 判断证据在给定时刻是否过期；零值 ExpiresAt 表示长期有效。
func (e Evidence) ExpiredAt(now time.Time) bool {
	return !e.ExpiresAt.IsZero() && now.After(e.ExpiresAt)
}

// HistoryEntry 活动历史引用，删除任务时先解除引用而不是留下悬空指针。
type HistoryEntry struct {
	At         time.Time
	Action     string
	TaskID     string // 可能在任务删除后被清空
	EvidenceID string
	Detail     string
}

// OverdueAt 判断任务在给定时刻是否已逾期且未通过。
func (t Task) OverdueAt(now time.Time) bool {
	return t.State != TaskPassed && !t.DueDate.IsZero() && now.After(t.DueDate)
}
