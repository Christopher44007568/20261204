// Package version 实现带检查点的版本存储。
// 回滚语义：回滚到某个检查点时，保留所有比该检查点更新的数据
// （检查点之后的更新保留新值，检查点之后的删除保持删除状态）；
// 只把检查点之后未再变动的记录恢复到检查点时刻的快照值。
package version

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var ErrNotFound = errors.New("version: record not found")

// Record 是一条数据的当前视图。
type Record struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updatedAt"`
	Deleted   bool      `json:"deleted,omitempty"`
}

// Checkpoint 标记某个时间点，供回滚使用。
type Checkpoint struct {
	ID   string    `json:"id"`
	When time.Time `json:"when"`
	Note string    `json:"note,omitempty"`
}

type revision struct {
	value     string
	updatedAt time.Time
	deleted   bool
}

type Store struct {
	mu          sync.RWMutex
	current     map[string]revision
	snapshots   map[string]map[string]revision // checkpointID -> 检查点时刻数据
	checkpoints []Checkpoint
	now         func() time.Time
}

func NewStore(clock func() time.Time) *Store {
	if clock == nil {
		clock = time.Now
	}
	return &Store{
		current:   map[string]revision{},
		snapshots: map[string]map[string]revision{},
		now:       clock,
	}
}

func cloneRevisions(in map[string]revision) map[string]revision {
	out := make(map[string]revision, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func (s *Store) Put(key, value string) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	rev := revision{value: value, updatedAt: s.now()}
	s.current[key] = rev
	return Record{Key: key, Value: rev.value, UpdatedAt: rev.updatedAt}
}

// Delete 也是一条“比检查点新”的数据，回滚后依然保持删除状态。
func (s *Store) Delete(key string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.current[key]; !ok {
		return Record{}, ErrNotFound
	}
	rev := revision{updatedAt: s.now(), deleted: true}
	s.current[key] = rev
	return Record{Key: key, UpdatedAt: rev.updatedAt, Deleted: true}, nil
}

func (s *Store) Get(key string) (Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rev, ok := s.current[key]
	if !ok {
		return Record{}, ErrNotFound
	}
	return Record{Key: key, Value: rev.value, UpdatedAt: rev.updatedAt, Deleted: rev.deleted}, nil
}

// List 返回未删除记录，按 key 排序，保证输出稳定。
func (s *Store) List() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sortedRecords(s.current, false)
}

func (s *Store) AddCheckpoint(id, note string) Checkpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint := Checkpoint{ID: id, When: s.now(), Note: note}
	s.checkpoints = append(s.checkpoints, checkpoint)
	s.snapshots[id] = cloneRevisions(s.current)
	return checkpoint
}

func (s *Store) Checkpoints() []Checkpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Checkpoint, len(s.checkpoints))
	copy(out, s.checkpoints)
	return out
}

// RollbackResult 描述回滚后哪些数据被保留、哪些被还原。
type RollbackResult struct {
	Checkpoint Checkpoint `json:"checkpoint"`
	Kept       []Record   `json:"kept"`
	Restored   []Record   `json:"restored"`
}

// Rollback 回滚到指定检查点：
//   - 当前版本时间戳晚于检查点的记录原样保留（更新保留新值、删除保持删除）；
//   - 其余记录恢复为检查点快照中的版本；
//   - 检查点之后新建且没有再变化的 key 会被移除。
func (s *Store) Rollback(checkpointID string) (RollbackResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var target Checkpoint
	found := false
	for _, checkpoint := range s.checkpoints {
		if checkpoint.ID == checkpointID {
			target = checkpoint
			found = true
			break
		}
	}
	if !found {
		return RollbackResult{}, ErrNotFound
	}
	snapshot := s.snapshots[checkpointID]

	result := RollbackResult{Checkpoint: target}
	next := map[string]revision{}

	for key, rev := range s.current {
		if rev.updatedAt.After(target.When) {
			next[key] = rev
			result.Kept = append(result.Kept,
				Record{Key: key, Value: rev.value, UpdatedAt: rev.updatedAt, Deleted: rev.deleted})
		}
	}
	for key, rev := range snapshot {
		if current, ok := s.current[key]; ok && current.updatedAt.After(target.When) {
			continue // 比检查点新的数据不允许被旧快照覆盖
		}
		next[key] = rev
		if !rev.deleted {
			result.Restored = append(result.Restored,
				Record{Key: key, Value: rev.value, UpdatedAt: rev.updatedAt})
		}
	}

	s.current = next
	sortRecords(result.Kept)
	sortRecords(result.Restored)
	return result, nil
}

// Snapshot 返回全部记录（含删除标记），测试与调试使用。
func (s *Store) Snapshot() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sortedRecords(s.current, true)
}

func sortedRecords(in map[string]revision, includeDeleted bool) []Record {
	result := make([]Record, 0, len(in))
	for key, rev := range in {
		if rev.deleted && !includeDeleted {
			continue
		}
		result = append(result, Record{
			Key: key, Value: rev.value, UpdatedAt: rev.updatedAt, Deleted: rev.deleted,
		})
	}
	sortRecords(result)
	return result
}

func sortRecords(records []Record) {
	sort.Slice(records, func(i, j int) bool { return records[i].Key < records[j].Key })
}
