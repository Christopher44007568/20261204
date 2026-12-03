package domain

import "time"

// 合同类型
const (
	TypePurchase   = "purchase"   // 采购
	TypeSales      = "sales"      // 销售
	TypeService    = "service"    // 服务
	TypeRealEstate = "realestate" // 不动产
)

// 对方主体类型
const (
	PartyEnterprise = "enterprise" // 企业
	PartyGovernment = "government" // 政府机关
	PartyIndividual = "individual" // 自然人
	PartyForeign    = "foreign"    // 境外主体
)

// 材料缺失级别
const (
	MissingBlocking   = "blocking"   // 阻断性材料，必须补齐
	MissingSuppl      = "supplement" // 补正性材料，可补件
	MissingSuggestion = "suggestion" // 建议性材料，仅提示
)

// 任务状态
const (
	TaskDraft         = "draft"         // 暂存
	TaskInReview      = "in_review"     // 审查中
	TaskSupplementing = "supplementing" // 待补件
	TaskReturned      = "returned"      // 已退回
	TaskCancelled     = "cancelled"     // 已取消（可续作）
	TaskTerminated    = "terminated"    // 已终止（只读归档）
	TaskApproved      = "approved"      // 审查通过
)

// 步骤状态
const (
	StepPending   = "pending"
	StepOpen      = "open"
	StepReopened  = "reopened"
	StepPassed    = "passed"
	StepRejected  = "rejected"
	StepSkipped   = "skipped"
	StepSuspended = "suspended" // 依赖材料缺失，等待补件
)

// 审查结论
const (
	ConclusionPass    = "pass"
	ConclusionReject  = "reject"
	ConclusionSuspend = "suspend" // 挂起待补
)

// Contract 合同受理信息（一个业务合同可有多个受理版本）
type Contract struct {
	ID               string    `json:"id"`
	Code             string    `json:"code"`
	Name             string    `json:"name"`
	Type             string    `json:"type"`
	Amount           int64     `json:"amount"` // 单位：元（整数避免浮点误差）
	Currency         string    `json:"currency"`
	Counterparty     string    `json:"counterparty"`
	CounterpartyType string    `json:"counterpartyType"`
	CurrentTaskID    string    `json:"currentTaskId"`
	CreatedAt        time.Time `json:"createdAt"`
}

// Material 材料要求及提交状态
type Material struct {
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Required     bool       `json:"required"`
	MissingLevel string     `json:"missingLevel"`
	DependsSteps []string   `json:"dependsSteps"` // 缺失时需要重开的审查步骤
	Submitted    bool       `json:"submitted"`
	FileName     string     `json:"fileName,omitempty"`
	SubmittedAt  *time.Time `json:"submittedAt,omitempty"`
}

// ReviewStep 审查步骤
type ReviewStep struct {
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	Order       int        `json:"order"`
	Active      bool       `json:"active"` // 本审查路径下是否启用
	Status      string     `json:"status"`
	Manual      bool       `json:"manual"` // 是否人工结论步骤
	Conclusion  string     `json:"conclusion,omitempty"`
	Comment     string     `json:"comment,omitempty"`
	Reviewer    string     `json:"reviewer,omitempty"`
	ReviewedAt  *time.Time `json:"reviewedAt,omitempty"`
	PathChanged bool       `json:"pathChanged,omitempty"` // 路径变化后需重新确认
	DependsMats []string   `json:"dependsMats,omitempty"`
}

// ActionRecord 操作历史（只追加）
type ActionRecord struct {
	ID        int       `json:"id"`
	TaskID    string    `json:"taskId"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor"`
	Comment   string    `json:"comment,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Duplicate bool      `json:"duplicate,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// ReviewTask 一次合同受理审查任务（即一个受理版本）
type ReviewTask struct {
	ID           string           `json:"id"`
	ContractID   string           `json:"contractId"`
	Version      int              `json:"version"`
	Status       string           `json:"status"`
	ReadOnly     bool             `json:"readOnly"`
	PrevStatus   string           `json:"prevStatus,omitempty"` // 取消暂存前的状态
	Source       string           `json:"source"`               // 新建 / 重新受理来源
	Snapshot     ContractSnapshot `json:"snapshot"`
	Materials    []Material       `json:"materials"`
	Steps        []ReviewStep     `json:"steps"`
	History      []ActionRecord   `json:"history"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	TerminatedAt *time.Time       `json:"terminatedAt,omitempty"`
}

// ContractSnapshot 任务创建时的合同要素快照（决定审查路径）
type ContractSnapshot struct {
	Type             string `json:"type"`
	Amount           int64  `json:"amount"`
	CounterpartyType string `json:"counterpartyType"`
	ContractCode     string `json:"contractCode"`
}

// RuleResult 规则引擎输出
type RuleResult struct {
	AmountTier string       `json:"amountTier"`
	PathKey    string       `json:"pathKey"`
	Materials  []Material   `json:"materials"`
	Steps      []ReviewStep `json:"steps"`
}
