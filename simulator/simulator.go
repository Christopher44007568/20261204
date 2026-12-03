package simulator

import (
	"context"
	"fmt"
	"sync"
	"time"

	"recttrack/api"
)

// session 单个调用方会话的数据空间，不同会话之间严格隔离。
type session struct {
	activities []api.ActivityRecord
	tasks      []api.TaskRecord
	evidence   []api.EvidenceRecord
}

// Simulator 监管检查整改跟踪接口模拟器。
// 内部按 sessionID 维护独立数据，并用互斥锁保证并发调用串行化，
// 并发请求只能观察到各自会话的数据，不会互相污染。
type Simulator struct {
	mu       sync.Mutex
	sessions map[string]*session
	now      func() time.Time
	seq      uint64
}

// New 创建模拟器，now 为 nil 时使用 time.Now。
func New(now func() time.Time) *Simulator {
	if now == nil {
		now = time.Now
	}
	return &Simulator{
		sessions: make(map[string]*session),
		now:      now,
	}
}

func (s *Simulator) getOrCreateSession(sessionID string) *session {
	sess, ok := s.sessions[sessionID]
	if !ok {
		sess = &session{}
		s.sessions[sessionID] = sess
	}
	return sess
}

// SeedActivities 向指定会话写入样例活动（测试/联调用）。
func (s *Simulator) SeedActivities(sessionID string, records ...api.ActivityRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.getOrCreateSession(sessionID)
	sess.activities = append(sess.activities, records...)
}

// SeedTasks 向指定会话写入样例任务（测试/联调用）。
func (s *Simulator) SeedTasks(sessionID string, records ...api.TaskRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.getOrCreateSession(sessionID)
	sess.tasks = append(sess.tasks, records...)
}

// UpdateActivity 按 ID 更新（不存在则插入）会话内的活动记录。
func (s *Simulator) UpdateActivity(sessionID string, rec api.ActivityRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.getOrCreateSession(sessionID)
	for i := range sess.activities {
		if sess.activities[i].ID == rec.ID {
			sess.activities[i] = rec
			return
		}
	}
	sess.activities = append(sess.activities, rec)
}

// UpdateTask 按 ID 更新（不存在则插入）会话内的任务记录。
func (s *Simulator) UpdateTask(sessionID string, rec api.TaskRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.getOrCreateSession(sessionID)
	for i := range sess.tasks {
		if sess.tasks[i].ID == rec.ID {
			sess.tasks[i] = rec
			return
		}
	}
	sess.tasks = append(sess.tasks, rec)
}

// ListActivities 拉取会话内活动；未知会话或无数据时返回空结果样例。
func (s *Simulator) ListActivities(ctx context.Context, sessionID string) (api.ListResponse[api.ActivityRecord], error) {
	if err := ctx.Err(); err != nil {
		return api.ListResponse[api.ActivityRecord]{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok || len(sess.activities) == 0 {
		return api.EmptyListSample[api.ActivityRecord](
			fmt.Sprintf("no activities for session %q", sessionID)), nil
	}
	data := append([]api.ActivityRecord(nil), sess.activities...)
	return api.ListResponse[api.ActivityRecord]{
		Data:    data,
		Total:   len(data),
		Empty:   false,
		Message: "ok",
	}, nil
}

// ListTasks 拉取会话内指定活动的任务；无匹配时返回空结果样例。
func (s *Simulator) ListTasks(ctx context.Context, sessionID, activityID string) (api.ListResponse[api.TaskRecord], error) {
	if err := ctx.Err(); err != nil {
		return api.ListResponse[api.TaskRecord]{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok {
		return api.EmptyListSample[api.TaskRecord](
			fmt.Sprintf("session %q not found", sessionID)), nil
	}
	var data []api.TaskRecord
	for _, task := range sess.tasks {
		if task.ActivityID == activityID {
			data = append(data, task)
		}
	}
	if len(data) == 0 {
		return api.EmptyListSample[api.TaskRecord](
			fmt.Sprintf("no tasks under activity %q", activityID)), nil
	}
	return api.ListResponse[api.TaskRecord]{
		Data:    data,
		Total:   len(data),
		Empty:   false,
		Message: "ok",
	}, nil
}

// UploadEvidence 在会话内上传证据并返回确认回执。
func (s *Simulator) UploadEvidence(ctx context.Context, sessionID string, record api.EvidenceRecord) (api.AckResponse, error) {
	if err := ctx.Err(); err != nil {
		return api.AckResponse{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.getOrCreateSession(sessionID)
	s.seq++
	if record.ID == "" {
		record.ID = fmt.Sprintf("sim-ev-%d", s.seq)
	}
	if record.ExpiresAt == "" {
		record.ExpiresAt = s.now().Add(30 * 24 * time.Hour).Format(time.RFC3339)
	}
	sess.evidence = append(sess.evidence, record)
	return api.AckResponse{
		OK:      true,
		ID:      record.ID,
		Message: "evidence accepted",
	}, nil
}

// EvidenceCount 返回会话内已上传证据数量，便于测试断言隔离效果。
func (s *Simulator) EvidenceCount(sessionID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok {
		return 0
	}
	return len(sess.evidence)
}
