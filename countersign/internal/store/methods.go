package store

import (
	"errors"
	"sort"

	"countersign/internal/domain"
)

var (
	ErrNotFound    = errors.New("item not found")
	ErrItemClosed  = errors.New("countersign item is closed")
	ErrBadReviewer = errors.New("unknown reviewer")
	ErrBadDecision = errors.New("invalid decision")
)

// ---- 模式（离线 / 超时 / 成功）----

func (s *Store) Mode() Mode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mode
}

func (s *Store) SetMode(m Mode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = m
	s.persistLocked()
}

// ---- 审查人与审查项 ----

func (s *Store) Reviewers() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.reviewers...)
}

func (s *Store) SetReviewers(reviewers []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviewers = append([]string(nil), reviewers...)
	s.persistLocked()
}

func (s *Store) validReviewerLocked(name string) bool {
	for _, r := range s.reviewers {
		if r == name {
			return true
		}
	}
	return false
}

// ListItems 返回按 ID 排序的审查项副本切片。
func (s *Store) ListItems() []*domain.Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.items))
	for id := range s.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*domain.Item, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.items[id])
	}
	return out
}

func (s *Store) GetItem(id string) (*domain.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it, ok := s.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return it, nil
}

// CreateItem 新建审查项。
func (s *Store) CreateItem(id, title, content string) *domain.Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	it := &domain.Item{
		ID:        id,
		Title:     title,
		Content:   content,
		Opinions:  map[string]*domain.Opinion{},
		Events:    []domain.ItemEvent{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	for _, r := range s.reviewers {
		it.Opinions[r] = &domain.Opinion{Reviewer: r, Versions: []domain.OpinionVersion{}}
	}
	s.items[id] = it
	s.persistLocked()
	return it
}

// SetClosed 关闭或重开审查项。关闭不会删除任何原始意见。
func (s *Store) SetClosed(id string, closed bool, actor string) (*domain.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	it.Closed = closed
	kind := "closed"
	if !closed {
		kind = "reopened"
	}
	it.Events = append(it.Events, domain.ItemEvent{
		Kind: kind, Actor: actor, CreatedAt: s.now(),
	})
	it.UpdatedAt = s.now()
	s.persistLocked()
	return it, nil
}
