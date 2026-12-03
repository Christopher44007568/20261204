package api

import "context"

// ListResponse 监管接口统一列表响应封装。
type ListResponse[T any] struct {
	Data    []T    `json:"data"`
	Total   int    `json:"total"`
	Empty   bool   `json:"empty"`
	Message string `json:"message"`
}

// AckResponse 写操作的确认响应。
type AckResponse struct {
	OK      bool   `json:"ok"`
	ID      string `json:"id"`
	Message string `json:"message"`
}

// EmptyListSample 返回空结果样例：零数据、total=0、empty=true。
// 模拟器在无匹配会话/对象时使用，保证调用方始终拿到结构稳定的空响应。
func EmptyListSample[T any](message string) ListResponse[T] {
	if message == "" {
		message = "no records"
	}
	return ListResponse[T]{
		Data:    []T{},
		Total:   0,
		Empty:   true,
		Message: message,
	}
}

// Client 监管检查整改跟踪接口契约，真实客户端与模拟器均实现该接口。
type Client interface {
	// ListActivities 按会话拉取整改活动；空结果返回 EmptyListSample 形态。
	ListActivities(ctx context.Context, sessionID string) (ListResponse[ActivityRecord], error)
	// ListTasks 按会话拉取整改任务；空结果返回 EmptyListSample 形态。
	ListTasks(ctx context.Context, sessionID, activityID string) (ListResponse[TaskRecord], error)
	// UploadEvidence 上传证据并返回确认。
	UploadEvidence(ctx context.Context, sessionID string, record EvidenceRecord) (AckResponse, error)
}

// ActivityRecord 接口层整改活动 DTO。
type ActivityRecord struct {
	ID           string `json:"id"`
	InspectionID string `json:"inspectionId"`
	FindingID    string `json:"findingId"`
	Title        string `json:"title"`
	State        string `json:"state"`
	TaskCount    int    `json:"taskCount"`
	UpdatedAt    string `json:"updatedAt"`
}

// TaskRecord 接口层整改任务 DTO。
type TaskRecord struct {
	ID         string `json:"id"`
	ActivityID string `json:"activityId"`
	Title      string `json:"title"`
	Owner      string `json:"owner"`
	State      string `json:"state"`
	DueDate    string `json:"dueDate"`
	Evidence   int    `json:"evidence"`
}

// EvidenceRecord 接口层证据 DTO。
type EvidenceRecord struct {
	ID        string `json:"id"`
	TaskID    string `json:"taskId"`
	Kind      string `json:"kind"`
	FileRef   string `json:"fileRef"`
	ExpiresAt string `json:"expiresAt"`
}
