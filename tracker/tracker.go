package tracker

import (
	"context"
	"fmt"
	"sync"
	"time"

	"recttrack/domain"
)

// Clock 抽象时间来源，便于测试证据过期与期限逻辑。
type Clock func() time.Time

// Tracker 监管检查整改跟踪服务。
// 所有方法均在互斥锁内执行，并发调用之间状态完全隔离、互不串扰。
type Tracker struct {
	mu          sync.Mutex
	now         Clock
	seq         uint64
	inspections map[string]domain.Inspection
	findings    map[string]domain.Finding
	activities  map[string]*domain.Activity
	tasks       map[string]*domain.Task
	evidence    map[string]*domain.Evidence
}

// New 创建跟踪器，clock 为 nil 时使用 time.Now。
func New(clock Clock) *Tracker {
	if clock == nil {
		clock = time.Now
	}
	return &Tracker{
		now:         clock,
		inspections: make(map[string]domain.Inspection),
		findings:    make(map[string]domain.Finding),
		activities:  make(map[string]*domain.Activity),
		tasks:       make(map[string]*domain.Task),
		evidence:    make(map[string]*domain.Evidence),
	}
}

func (t *Tracker) nextID(prefix string) string {
	t.seq++
	return fmt.Sprintf("%s-%d", prefix, t.seq)
}

func (t *Tracker) appendHistory(a *domain.Activity, action, taskID, evidenceID, detail string) {
	a.History = append(a.History, domain.HistoryEntry{
		At:         t.now(),
		Action:     action,
		TaskID:     taskID,
		EvidenceID: evidenceID,
		Detail:     detail,
	})
	a.UpdatedAt = t.now()
}

func (t *Tracker) mustActivity(id string) (*domain.Activity, error) {
	a, ok := t.activities[id]
	if !ok {
		return nil, fmt.Errorf("%w: activity %q", domain.ErrNotFound, id)
	}
	return a, nil
}

func (t *Tracker) mustTask(id string) (*domain.Task, error) {
	task, ok := t.tasks[id]
	if !ok {
		return nil, fmt.Errorf("%w: task %q", domain.ErrNotFound, id)
	}
	return task, nil
}

// GetInspection 返回检查的副本。
func (t *Tracker) GetInspection(id string) (domain.Inspection, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	insp, ok := t.inspections[id]
	if !ok {
		return domain.Inspection{}, fmt.Errorf("%w: inspection %q", domain.ErrNotFound, id)
	}
	return insp, nil
}

// GetActivity 返回活动及其任务、证据的深拷贝快照。
func (t *Tracker) GetActivity(ctx context.Context, id string) (domain.Activity, map[string]domain.Task, map[string]domain.Evidence, error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	a, err := t.mustActivity(id)
	if err != nil {
		return domain.Activity{}, nil, nil, err
	}
	return t.snapshotLocked(a)
}

func (t *Tracker) snapshotLocked(a *domain.Activity) (domain.Activity, map[string]domain.Task, map[string]domain.Evidence, error) {
	activityCopy := *a
	activityCopy.TaskIDs = append([]string(nil), a.TaskIDs...)
	activityCopy.ReviewEvidence = append([]domain.Evidence(nil), a.ReviewEvidence...)
	activityCopy.History = append([]domain.HistoryEntry(nil), a.History...)

	tasks := make(map[string]domain.Task, len(a.TaskIDs))
	evidences := make(map[string]domain.Evidence)
	for _, taskID := range a.TaskIDs {
		task, ok := t.tasks[taskID]
		if !ok {
			return domain.Activity{}, nil, nil, fmt.Errorf("%w: task %q referenced by activity %q", domain.ErrNotFound, taskID, a.ID)
		}
		taskCopy := *task
		taskCopy.EvidenceIDs = append([]string(nil), task.EvidenceIDs...)
		tasks[task.ID] = taskCopy
		for _, evID := range task.EvidenceIDs {
			if _, seen := evidences[evID]; seen {
				continue
			}
			ev, ok := t.evidence[evID]
			if !ok {
				return domain.Activity{}, nil, nil, fmt.Errorf("%w: evidence %q referenced by task %q", domain.ErrNotFound, evID, task.ID)
			}
			evidences[ev.ID] = *ev
		}
	}
	for _, ev := range a.ReviewEvidence {
		evidences[ev.ID] = ev
	}
	return activityCopy, tasks, evidences, nil
}

// ListActivities 返回跟踪器内全部活动的快照。
func (t *Tracker) ListActivities(ctx context.Context) ([]domain.Activity, error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]domain.Activity, 0, len(t.activities))
	for _, a := range t.activities {
		snap, _, _, err := t.snapshotLocked(a)
		if err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	return out, nil
}
