package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"contractreview/internal/domain"
)

var (
	ErrNotFound = errors.New("记录不存在")
)

// dumpFile 持久化文件结构
type dumpFile struct {
	Contracts     []domain.Contract   `json:"contracts"`
	Tasks         []domain.ReviewTask `json:"tasks"`
	ActionCounter int                 `json:"actionCounter"`
	TaskSeq       int                 `json:"taskSeq"`
	ContractSeq   int                 `json:"contractSeq"`
}

// Store 内存存储 + JSON 落盘，所有变更串行化
type Store struct {
	mu            sync.Mutex
	contracts     map[string]*domain.Contract
	tasks         map[string]*domain.ReviewTask
	actionCounter int
	taskSeq       int
	contractSeq   int
	persistPath   string
}

func New(persistPath string) *Store {
	s := &Store{
		contracts:   map[string]*domain.Contract{},
		tasks:       map[string]*domain.ReviewTask{},
		persistPath: persistPath,
	}
	s.load()
	return s
}

func (s *Store) Lock()   { s.mu.Lock() }
func (s *Store) Unlock() { s.mu.Unlock() }

func (s *Store) NextContractSeq() int {
	s.contractSeq++
	return s.contractSeq
}

func (s *Store) NextTaskSeq() int {
	s.taskSeq++
	return s.taskSeq
}

func (s *Store) NextActionID() int {
	s.actionCounter++
	return s.actionCounter
}

func (s *Store) SaveContract(c *domain.Contract) {
	s.contracts[c.ID] = c
}

func (s *Store) GetContract(id string) (*domain.Contract, error) {
	c, ok := s.contracts[id]
	if !ok {
		return nil, fmt.Errorf("%w: contract %s", ErrNotFound, id)
	}
	return c, nil
}

func (s *Store) ListContracts() []domain.Contract {
	out := make([]domain.Contract, 0, len(s.contracts))
	for _, c := range s.contracts {
		out = append(out, *c)
	}
	return out
}

func (s *Store) SaveTask(t *domain.ReviewTask) {
	s.tasks[t.ID] = t
}

func (s *Store) GetTask(id string) (*domain.ReviewTask, error) {
	t, ok := s.tasks[id]
	if !ok {
		return nil, fmt.Errorf("%w: task %s", ErrNotFound, id)
	}
	return t, nil
}

func (s *Store) ListTasks() []domain.ReviewTask {
	out := make([]domain.ReviewTask, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, *t)
	}
	return out
}

// ListTasksByContract 返回某合同的全部受理版本，按版本号排序
func (s *Store) ListTasksByContract(contractID string) []domain.ReviewTask {
	out := []domain.ReviewTask{}
	for _, t := range s.tasks {
		if t.ContractID == contractID {
			out = append(out, *t)
		}
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Version < out[i].Version {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// Persist 在锁内调用，落盘当前全部数据
func (s *Store) Persist() error {
	if s.persistPath == "" {
		return nil
	}
	dump := dumpFile{
		Contracts:     s.ListContracts(),
		Tasks:         s.ListTasks(),
		ActionCounter: s.actionCounter,
		TaskSeq:       s.taskSeq,
		ContractSeq:   s.contractSeq,
	}
	data, err := json.MarshalIndent(dump, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.persistPath), 0o755); err != nil {
		return err
	}
	tmp := s.persistPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.persistPath)
}

func (s *Store) load() {
	if s.persistPath == "" {
		return
	}
	data, err := os.ReadFile(s.persistPath)
	if err != nil {
		return
	}
	var dump dumpFile
	if err := json.Unmarshal(data, &dump); err != nil {
		return
	}
	s.actionCounter = dump.ActionCounter
	s.taskSeq = dump.TaskSeq
	s.contractSeq = dump.ContractSeq
	for i := range dump.Contracts {
		c := dump.Contracts[i]
		s.contracts[c.ID] = &c
	}
	for i := range dump.Tasks {
		t := dump.Tasks[i]
		s.tasks[t.ID] = &t
	}
}
