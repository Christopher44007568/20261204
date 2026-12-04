package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Locator 描述一条引文在来源页面中的定位信息。
// 定位采用分层回退策略：CSS/XPath 优先，失败后按上下文文本重新定位。
type Locator struct {
	StartXPath  string `json:"startXPath"`
	StartOffset int    `json:"startOffset"`
	EndXPath    string `json:"endXPath"`
	EndOffset   int    `json:"endOffset"`
	// 引文前后的可见文本上下文，用于页面结构改变后重新定位。
	Prefix string `json:"prefix"`
	Suffix string `json:"suffix"`
}

// Excerpt 是一条网页摘录。同时保存可见文本、标题路径与来源身份。
type Excerpt struct {
	ID          string    `json:"id"`
	Text        string    `json:"text"`
	TitlePath   string    `json:"titlePath"`
	SourceID    string    `json:"sourceId"`
	SourcePath  string    `json:"sourcePath"`
	SourceTitle string    `json:"sourceTitle"`
	Locator     Locator   `json:"locator"`
	Note        string    `json:"note"`
	Status      string    `json:"status"` // active | stale
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

var ErrNotFound = errors.New("excerpt not found")

// Store 是摘录的内存存储，并通过原子重写持久化到 JSON 文件。
type Store struct {
	mu       sync.RWMutex
	path     string
	excerpts map[string]*Excerpt
}

func New(path string) (*Store, error) {
	s := &Store{path: path, excerpts: make(map[string]*Excerpt)}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var items []Excerpt
	if err := json.Unmarshal(data, &items); err != nil {
		return fmt.Errorf("解析摘录文件 %s: %w", s.path, err)
	}
	for i := range items {
		s.excerpts[items[i].ID] = &items[i]
	}
	return nil
}

// persist 必须在持有写锁时调用。
func (s *Store) persist() error {
	items := make([]Excerpt, 0, len(s.excerpts))
	for _, item := range s.excerpts {
		items = append(items, *item)
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("ex-%d", time.Now().UnixNano())
	}
	return "ex-" + hex.EncodeToString(b[:])
}

func clone(in Excerpt) Excerpt {
	out := in
	out.Locator = in.Locator
	return out
}

func (s *Store) List() []Excerpt {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]Excerpt, 0, len(s.excerpts))
	for _, item := range s.excerpts {
		items = append(items, clone(*item))
	}
	return items
}

func (s *Store) ListBySource(sourceID string) []Excerpt {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]Excerpt, 0)
	for _, item := range s.excerpts {
		if item.SourceID == sourceID {
			items = append(items, clone(*item))
		}
	}
	return items
}

func (s *Store) Get(id string) (Excerpt, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.excerpts[id]
	if !ok {
		return Excerpt{}, ErrNotFound
	}
	return clone(*item), nil
}

func (s *Store) Create(item Excerpt) (Excerpt, error) {
	if item.Text == "" {
		return Excerpt{}, errors.New("摘录文本不能为空")
	}
	if item.SourceID == "" || item.SourcePath == "" {
		return Excerpt{}, errors.New("来源身份与来源路径不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	item.ID = newID()
	item.CreatedAt = now
	item.UpdatedAt = now
	if item.Status == "" {
		item.Status = "active"
	}
	stored := clone(item)
	s.excerpts[stored.ID] = &stored
	if err := s.persist(); err != nil {
		delete(s.excerpts, stored.ID)
		return Excerpt{}, err
	}
	return clone(stored), nil
}

// SetStatus 更新 active/stale 状态，定位失败时由前端回写。
func (s *Store) SetStatus(id, status string) (Excerpt, error) {
	if status != "active" && status != "stale" {
		return Excerpt{}, errors.New("非法状态")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.excerpts[id]
	if !ok {
		return Excerpt{}, ErrNotFound
	}
	item.Status = status
	item.UpdatedAt = time.Now().UTC()
	if err := s.persist(); err != nil {
		return Excerpt{}, err
	}
	return clone(*item), nil
}

func (s *Store) UpdateNote(id, note string) (Excerpt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.excerpts[id]
	if !ok {
		return Excerpt{}, ErrNotFound
	}
	item.Note = note
	item.UpdatedAt = time.Now().UTC()
	if err := s.persist(); err != nil {
		return Excerpt{}, err
	}
	return clone(*item), nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.excerpts[id]; !ok {
		return ErrNotFound
	}
	previous := s.excerpts[id]
	delete(s.excerpts, id)
	if err := s.persist(); err != nil {
		s.excerpts[id] = previous
		return err
	}
	return nil
}
