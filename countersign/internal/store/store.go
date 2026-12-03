package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"countersign/internal/domain"
)

// Mode 控制后端接口行为，用于本地测试离线/超时/成功三种链路。
type Mode string

const (
	ModeSuccess Mode = "success"
	ModeOffline Mode = "offline"
	ModeTimeout Mode = "timeout"
)

// IdempotentRecord 记录一次幂等投递的处理结果。
type IdempotentRecord struct {
	Status  int             `json:"status"`
	Body    json.RawMessage `json:"body"`
	SavedAt time.Time       `json:"savedAt"`
}

// Snapshot 是持久化文件的完整结构。
type Snapshot struct {
	Reviewers   []string                    `json:"reviewers"`
	Items       map[string]*domain.Item     `json:"items"`
	Idempotency map[string]IdempotentRecord `json:"idempotency"`
	Mode        Mode                        `json:"mode"`
}

// Store 是会签数据的并发安全内存存储，并落盘持久化。
type Store struct {
	mu          sync.RWMutex
	persistPath string
	reviewers   []string
	items       map[string]*domain.Item
	idempotency map[string]IdempotentRecord
	mode        Mode
	now         func() time.Time
}

func New(persistPath string, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	s := &Store{
		persistPath: persistPath,
		reviewers:   []string{},
		items:       map[string]*domain.Item{},
		idempotency: map[string]IdempotentRecord{},
		mode:        ModeSuccess,
		now:         now,
	}
	s.load()
	return s
}

func (s *Store) snapshotLocked() Snapshot {
	return Snapshot{
		Reviewers:   append([]string(nil), s.reviewers...),
		Items:       s.items,
		Idempotency: s.idempotency,
		Mode:        s.mode,
	}
}

// persistLocked 把当前状态原子写入磁盘。
func (s *Store) persistLocked() {
	if s.persistPath == "" {
		return
	}
	data, err := json.MarshalIndent(s.snapshotLocked(), "", "  ")
	if err != nil {
		return
	}
	tmp := s.persistPath + ".tmp"
	if err := os.MkdirAll(filepath.Dir(s.persistPath), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, s.persistPath)
}

func (s *Store) load() {
	if s.persistPath == "" {
		return
	}
	data, err := os.ReadFile(s.persistPath)
	if err != nil {
		return
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return
	}
	s.reviewers = snap.Reviewers
	if snap.Items != nil {
		s.items = snap.Items
	}
	if snap.Idempotency != nil {
		s.idempotency = snap.Idempotency
	}
	if snap.Mode != "" {
		s.mode = snap.Mode
	}
}
