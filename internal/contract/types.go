package contract

// 合同行生命周期状态。状态码与中文标签同时返回，前端无需再维护映射。
const (
	StatusDraft         = "draft"
	StatusPendingReview = "pending_review"
	StatusSynced        = "synced"
	StatusRejected      = "rejected"
)

var statusLabels = map[string]string{
	StatusDraft:         "草稿",
	StatusPendingReview: "待审草稿",
	StatusSynced:        "已同步",
	StatusRejected:      "已驳回",
}

// StatusLabel 返回状态的中文展示名，未知状态统一标记为未知。
func StatusLabel(status string) string {
	if label, ok := statusLabels[status]; ok {
		return label
	}
	return "未知"
}

// IsSynced 仅已同步状态计入同步；待审草稿、草稿、已驳回都不计入。
func IsSynced(status string) bool {
	return status == StatusSynced
}

// ContractLine 是采购合同环节的一条明细行。
type ContractLine struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Category    string  `json:"category"`
	Amount      float64 `json:"amount"`
	Status      string  `json:"status"`
	StatusLabel string  `json:"statusLabel"`
	Synced      bool    `json:"synced"`
	UpdatedAt   string  `json:"updatedAt"`
}

// SyncStats 汇总合同行的同步情况。
type SyncStats struct {
	Total         int `json:"total"`
	Synced        int `json:"synced"`
	PendingReview int `json:"pendingReview"`
	Draft         int `json:"draft"`
	Rejected      int `json:"rejected"`
}

// ContractRecord 按业务键返回的模拟合同记录。
type ContractRecord struct {
	BusinessKey string         `json:"businessKey"`
	Supplier    string         `json:"supplier"`
	Title       string         `json:"title"`
	Status      string         `json:"status"`
	StatusLabel string         `json:"statusLabel"`
	Stats       SyncStats      `json:"stats"`
	Lines       []ContractLine `json:"lines"`
}

// Checkpoint 是合同环节的旧检查点，保存当时的明细行快照。
type Checkpoint struct {
	ID          string         `json:"id"`
	BusinessKey string         `json:"businessKey"`
	Note        string         `json:"note"`
	CreatedAt   string         `json:"createdAt"`
	Snapshot    []ContractLine `json:"snapshot"`
}

// RollbackResult 描述回退结果，并重新计算同步统计。
type RollbackResult struct {
	CheckpointID      string         `json:"checkpointId"`
	BusinessKey       string         `json:"businessKey"`
	RestoredLineCount int            `json:"restoredLineCount"`
	Stats             SyncStats      `json:"stats"`
	Record            ContractRecord `json:"record"`
}

// FilterRequest 表示某个视图的过滤条件，过滤只影响该视图的可见行。
type FilterRequest struct {
	Statuses []string `json:"statuses"`
}

// FilterView 是一次过滤的结果，附带被隐藏行数，底层数据不发生变化。
type FilterView struct {
	BusinessKey  string         `json:"businessKey"`
	VisibleLines []ContractLine `json:"visibleLines"`
	HiddenCount  int            `json:"hiddenCount"`
	TotalCount   int            `json:"totalCount"`
}
