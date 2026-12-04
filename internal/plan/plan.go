package plan

import "time"

// ReleaseType 版本类型，切换后模板自动调整。
type ReleaseType string

const (
	ReleaseStandard ReleaseType = "standard"
	ReleaseHotfix   ReleaseType = "hotfix"
	ReleaseMajor    ReleaseType = "major"
)

// StepStatus 步骤执行状态。
type StepStatus string

const (
	StepPending   StepStatus = "pending"
	StepRunning   StepStatus = "running"
	StepSucceeded StepStatus = "succeeded"
	StepFailed    StepStatus = "failed"
)

// Step 回滚步骤。Critical 步骤被删除时阻止提交。
type Step struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Critical    bool       `json:"critical"`
	DataVersion string     `json:"dataVersion"`
	Status      StepStatus `json:"status"`
	Confirmed   bool       `json:"confirmed"`
	ReadOnly    bool       `json:"readOnly"`
	MustReview  bool       `json:"mustReview"`
	Reviewed    bool       `json:"reviewed"`
}

// TriggerCondition 回滚触发条件，必须绑定版本。
type TriggerCondition struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	Condition string `json:"condition"`
}

// VerificationStep 验证步骤，版本须与触发条件一致。
type VerificationStep struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Action  string `json:"action"`
}

// Plan 发布回滚预案表单。
type Plan struct {
	ID                string             `json:"id"`
	ReleaseType       ReleaseType        `json:"releaseType"`
	Version           string             `json:"version"`
	TriggerConditions []TriggerCondition `json:"triggerConditions"`
	DataCompatibility string             `json:"dataCompatibility"`
	Roles             []string           `json:"roles"`
	VerificationSteps []VerificationStep `json:"verificationSteps"`
	CommunicationList []string           `json:"communicationList"`
	Steps             []Step             `json:"steps"`
	Failed            bool               `json:"failed"`
	UpdatedAt         time.Time          `json:"updatedAt"`
}

// Issue 一致性检查结果。Blocking 为 true 时阻止提交。
type Issue struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Blocking bool   `json:"blocking"`
	StepID   string `json:"stepId,omitempty"`
}

// LogEntry 操作日志，可还原输入版本与出错位置。
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Action    string    `json:"action"`
	Version   string    `json:"version"`
	StepID    string    `json:"stepId,omitempty"`
	Filters   string    `json:"filters,omitempty"`
	Error     string    `json:"error,omitempty"`
}
