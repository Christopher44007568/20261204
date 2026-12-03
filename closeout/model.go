package closeout

import "time"

// Stage 是关闭核查的四个阶段。
type Stage string

const (
	StageCause        Stage = "原因"
	StageImpact       Stage = "影响"
	StageCorrective   Stage = "纠正措施"
	StageVerification Stage = "验证证据"
)

// Stages 按流程顺序返回四个阶段。
func Stages() []Stage {
	return []Stage{StageCause, StageImpact, StageCorrective, StageVerification}
}

// IncidentStatus 是事件当前的处理状态。
type IncidentStatus string

const (
	StatusPendingReview IncidentStatus = "待复核"
	StatusClosed        IncidentStatus = "已关闭"
)

// GateItem 是某个阶段下需要逐项满足的门槛项。
type GateItem struct {
	ID         string
	Stage      Stage
	Name       string
	Key        bool // 关键门槛：其证据被删除会导致已关闭状态失效
	EvidenceID string
	Proven     bool
}

// Evidence 是支撑门槛项的证据。删除为软删除，快照中保留副本。
type Evidence struct {
	ID         string
	GateItemID string
	Title      string
	Content    string
	CreatedAt  time.Time
	Deleted    bool
	DeletedAt  *time.Time
}

// GateSnapshot 是封存时某个门槛项的只读快照。
type GateSnapshot struct {
	Item     GateItem
	Evidence *Evidence // 封存时刻的证据副本（已删除的不会进入关闭快照）
}

// CloseRecord 是一次成功关闭的记录。
type CloseRecord struct {
	Version  int
	ClosedAt time.Time
	ClosedBy string
	Reason   string
}

// VersionSnapshot 是某个处理版本被封存时的完整不可变快照。
type VersionSnapshot struct {
	Version     int
	ClosedAt    time.Time
	ClosedBy    string
	CloseReason string
	Gates       map[Stage][]GateSnapshot
	Evidences   []Evidence // 封存时刻全部在档证据的副本
}

// Version 是事件的一个处理版本。Sealed 之后不可再写。
type Version struct {
	Version     int
	Sealed      bool
	OpenedAt    time.Time
	ClosedAt    *time.Time
	ClosedBy    string
	CloseReason string
	Gates       map[Stage][]*GateItem
	Evidence    map[string]*Evidence
	Snapshot    *VersionSnapshot
}

// Incident 是被核查的源对象（事件）。
type Incident struct {
	ID             string
	Title          string
	Status         IncidentStatus
	CurrentVersion int
	Versions       map[int]*Version
	SourceDeleted  bool // 源对象被删除：历史只读，当前操作仍可继续
	CreatedAt      time.Time
}
