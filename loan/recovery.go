package loan

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// TaskStatus tracks a parked operation through its lifecycle.
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskSucceeded TaskStatus = "succeeded"
)

// RecoveryTask is a parked operation whose dependency could not be
// satisfied. It carries enough context to retry deterministically and
// explicitly records the failed step instead of inventing defaults.
type RecoveryTask struct {
	ID             string
	ApplicationID  string
	Op             string
	BaseVersion    int
	FailedStep     string
	FailureReason  string
	Status         TaskStatus
	IdempotencyKey string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type recoveryQueue struct {
	mu    sync.Mutex
	tasks map[string]*RecoveryTask
	seq   int
}

func newRecoveryQueue() *recoveryQueue {
	return &recoveryQueue{tasks: map[string]*RecoveryTask{}}
}

func (q *recoveryQueue) enqueue(appID, op string, baseVersion int, step string, cause error, idemKey string, now time.Time) *RecoveryTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, existing := range q.tasks {
		if existing.ApplicationID == appID && existing.Op == op && existing.Status == TaskPending &&
			(existing.IdempotencyKey == idemKey || idemKey == "") {
			// One parked operation keeps a single, stable task record as it
			// moves between failed steps during retries.
			existing.FailedStep = step
			existing.FailureReason = cause.Error()
			existing.BaseVersion = baseVersion
			existing.UpdatedAt = now.UTC()
			return cloneTask(existing)
		}
	}
	q.seq++
	task := &RecoveryTask{
		ID:             fmt.Sprintf("rt-%s-%d", appID, q.seq),
		ApplicationID:  appID,
		Op:             op,
		BaseVersion:    baseVersion,
		FailedStep:     step,
		FailureReason:  cause.Error(),
		Status:         TaskPending,
		IdempotencyKey: idemKey,
		CreatedAt:      now.UTC(),
		UpdatedAt:      now.UTC(),
	}
	q.tasks[task.ID] = task
	return cloneTask(task)
}

func (q *recoveryQueue) get(id string) (*RecoveryTask, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	task, ok := q.tasks[id]
	if !ok {
		return nil, false
	}
	return cloneTask(task), true
}

func (q *recoveryQueue) markSucceeded(id string, now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if task, ok := q.tasks[id]; ok {
		task.Status = TaskSucceeded
		task.UpdatedAt = now.UTC()
	}
}

func (q *recoveryQueue) listPending(appID string) []*RecoveryTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]*RecoveryTask, 0)
	for _, task := range q.tasks {
		if task.Status == TaskPending && (appID == "" || task.ApplicationID == appID) {
			out = append(out, cloneTask(task))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func cloneTask(t *RecoveryTask) *RecoveryTask {
	copy := *t
	return &copy
}

// ListRecoveryTasks exposes pending tasks, optionally filtered by application.
func (s *Service) ListRecoveryTasks(appID string) []*RecoveryTask {
	return s.recovery.listPending(appID)
}

// GetRecoveryTask returns one recovery task.
func (s *Service) GetRecoveryTask(id string) (*RecoveryTask, error) {
	task, ok := s.recovery.get(id)
	if !ok {
		return nil, fmt.Errorf("%w: recovery task %q", ErrNotFound, id)
	}
	return task, nil
}
