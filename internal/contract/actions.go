package contract

import (
	"fmt"
	"time"
)

// UpdateLineStatus 修改某条合同行状态并重新计算同步统计。
func (s *Store) UpdateLineStatus(businessKey, lineID, status string) (ContractRecord, error) {
	if _, ok := statusLabels[status]; !ok {
		return ContractRecord{}, fmt.Errorf("未知状态 %q", status)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[businessKey]
	if !ok {
		return ContractRecord{}, fmt.Errorf("业务键 %s 不存在", businessKey)
	}
	for i := range record.Lines {
		if record.Lines[i].ID == lineID {
			decorate(&record.Lines[i], s.now().UTC().Format(time.RFC3339))
			record.Lines[i].Status = status
			decorate(&record.Lines[i], record.Lines[i].UpdatedAt)
			record.Stats = computeStats(record.Lines)
			return cloneRecord(record), nil
		}
	}
	return ContractRecord{}, fmt.Errorf("合同行 %s 不存在", lineID)
}

// Filter 仅按条件筛选视图可见行，不写入、不删除任何底层合同行。
// 两处界面同时使用时，各自调用各自拿到独立的过滤结果。
func (s *Store) Filter(businessKey string, req FilterRequest) (FilterView, error) {
	record, err := s.GetRecord(businessKey)
	if err != nil {
		return FilterView{}, err
	}
	allowed := map[string]bool{}
	for _, status := range req.Statuses {
		allowed[status] = true
	}
	view := FilterView{BusinessKey: businessKey, TotalCount: len(record.Lines)}
	for _, line := range record.Lines {
		if len(allowed) == 0 || allowed[line.Status] {
			view.VisibleLines = append(view.VisibleLines, cloneLine(line))
		}
	}
	view.HiddenCount = view.TotalCount - len(view.VisibleLines)
	return view, nil
}

// CreateCheckpoint 为指定业务键保存当前明细行快照。
func (s *Store) CreateCheckpoint(businessKey, note string) (Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[businessKey]
	if !ok {
		return Checkpoint{}, fmt.Errorf("业务键 %s 不存在", businessKey)
	}
	checkpoint := &Checkpoint{
		ID:          "CP-" + s.now().UTC().Format("20060102-150405"),
		BusinessKey: businessKey,
		Note:        note,
		CreatedAt:   s.now().UTC().Format(time.RFC3339),
		Snapshot:    cloneLines(record.Lines),
	}
	if _, ok := s.checkpoints[businessKey]; !ok {
		s.checkpoints[businessKey] = map[string]*Checkpoint{}
	}
	s.checkpoints[businessKey][checkpoint.ID] = checkpoint
	return *checkpoint, nil
}

// ListCheckpoints 返回某业务键下的检查点元数据（不含快照正文）。
func (s *Store) ListCheckpoints(businessKey string) ([]Checkpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	group, ok := s.checkpoints[businessKey]
	if !ok {
		return nil, fmt.Errorf("业务键 %s 不存在", businessKey)
	}
	out := make([]Checkpoint, 0, len(group))
	for _, checkpoint := range group {
		meta := *checkpoint
		meta.Snapshot = nil
		out = append(out, meta)
	}
	return out, nil
}

// Rollback 把合同环节恢复到旧检查点，并基于恢复后的状态重新计算同步统计。
// 待审草稿在统计中保持 pendingReview，绝不计入 synced。
func (s *Store) Rollback(businessKey, checkpointID string) (RollbackResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[businessKey]
	if !ok {
		return RollbackResult{}, fmt.Errorf("业务键 %s 不存在", businessKey)
	}
	group, ok := s.checkpoints[businessKey]
	if !ok {
		return RollbackResult{}, fmt.Errorf("业务键 %s 没有检查点", businessKey)
	}
	checkpoint, ok := group[checkpointID]
	if !ok {
		return RollbackResult{}, fmt.Errorf("检查点 %s 不存在", checkpointID)
	}

	record.Lines = cloneLines(checkpoint.Snapshot)
	for i := range record.Lines {
		decorate(&record.Lines[i], record.Lines[i].UpdatedAt)
	}
	record.Stats = computeStats(record.Lines)

	result := RollbackResult{
		CheckpointID:      checkpoint.ID,
		BusinessKey:       businessKey,
		RestoredLineCount: len(record.Lines),
		Stats:             record.Stats,
		Record:            cloneRecord(record),
	}
	return result, nil
}
