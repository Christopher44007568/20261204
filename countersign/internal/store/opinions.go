package store

import (
	"fmt"

	"countersign/internal/domain"
)

// UpsertOpinion 记录或更新一条审查意见。
// 每次更新都追加一个不可变历史版本；关闭会签后拒绝写入。
func (s *Store) UpsertOpinion(itemID, reviewer string, decision domain.Decision, comment string) (*domain.Item, error) {
	if !domain.ValidDecision(decision) {
		return nil, ErrBadDecision
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	it, ok := s.items[itemID]
	if !ok {
		return nil, ErrNotFound
	}
	if it.Closed {
		return nil, ErrItemClosed
	}
	if !s.validReviewerLocked(reviewer) {
		return nil, ErrBadReviewer
	}

	op, ok := it.Opinions[reviewer]
	if !ok {
		op = &domain.Opinion{Reviewer: reviewer, Versions: []domain.OpinionVersion{}}
		it.Opinions[reviewer] = op
	}
	ver := domain.OpinionVersion{
		Seq:       len(op.Versions) + 1,
		Reviewer:  reviewer,
		Decision:  decision,
		Comment:   comment,
		CreatedAt: s.now(),
	}
	op.Versions = append(op.Versions, ver)
	cur := ver
	op.Current = &cur

	it.Events = append(it.Events, domain.ItemEvent{
		Kind: "opinion_updated", Actor: reviewer,
		Detail:    fmt.Sprintf("decision=%s seq=%d", decision, ver.Seq),
		CreatedAt: s.now(),
	})
	it.UpdatedAt = s.now()
	s.persistLocked()
	return it, nil
}

// WithdrawOpinion 撤回当前意见：标记撤回并保留全部历史版本，
// 汇总重算后不再维持通过状态。
func (s *Store) WithdrawOpinion(itemID, reviewer, reason string) (*domain.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	it, ok := s.items[itemID]
	if !ok {
		return nil, ErrNotFound
	}
	if it.Closed {
		return nil, ErrItemClosed
	}
	op, ok := it.Opinions[reviewer]
	if !ok || len(op.Versions) == 0 {
		return nil, fmt.Errorf("no opinion to withdraw: %w", ErrNotFound)
	}

	last := op.Versions[len(op.Versions)-1]
	last.Withdrawn = true
	op.Versions[len(op.Versions)-1] = last
	cur := last
	op.Current = &cur

	it.Events = append(it.Events, domain.ItemEvent{
		Kind: "opinion_withdrawn", Actor: reviewer,
		Detail: reason, CreatedAt: s.now(),
	})
	it.UpdatedAt = s.now()
	s.persistLocked()
	return it, nil
}

// AddSupplement 添加用户补充说明，只作用于目标审查项，不影响其它条目。
func (s *Store) AddSupplement(itemID, noteID, author, content string) (*domain.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	it, ok := s.items[itemID]
	if !ok {
		return nil, ErrNotFound
	}
	if it.Closed {
		return nil, ErrItemClosed
	}
	note := domain.SupplementNote{
		ID: noteID, Author: author, Content: content,
		TargetID: itemID, CreatedAt: s.now(),
	}
	it.Supplements = append(it.Supplements, note)
	it.Events = append(it.Events, domain.ItemEvent{
		Kind: "supplement_added", Actor: author,
		Detail: noteID, CreatedAt: s.now(),
	})
	it.UpdatedAt = s.now()
	s.persistLocked()
	return it, nil
}

// ---- 幂等：重复投递只保留一份结果 ----

// LookupIdempotency 返回已处理过的幂等键结果。
func (s *Store) LookupIdempotency(key string) (IdempotentRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.idempotency[key]
	return rec, ok
}

// SaveIdempotency 保存一次成功处理的响应；同键重复投递直接复用。
func (s *Store) SaveIdempotency(key string, status int, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.idempotency[key]; exists {
		return
	}
	s.idempotency[key] = IdempotentRecord{
		Status: status, Body: append([]byte(nil), body...), SavedAt: s.now(),
	}
	s.persistLocked()
}
