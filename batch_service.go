package research

import (
	"fmt"
	"sort"
	"strings"
)

func (s *Service) ProcessBatch(records []BatchRecord) (*BatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	result := &BatchResult{ProcessedAt: now, Records: []BatchRecordResult{}, States: []BatchState{}}
	for index, input := range records {
		record := cloneBatchRecord(input)
		key := strings.TrimSpace(record.BusinessKey)
		if key == "" {
			return nil, validationError(fmt.Errorf("%w: batch record %d has no businessKey", ErrValidation, index))
		}
		record.BusinessKey = key
		if record.ID == "" {
			record.ID = fmt.Sprintf("BATCH-%03d", index+1)
		}
		if record.ReceivedAt.IsZero() {
			record.ReceivedAt = now
		}
		state := s.batchStates[key]
		if state == nil {
			state = &BatchState{BusinessKey: key, Archived: []BatchRecord{}}
			s.batchStates[key] = state
		}

		switch {
		case record.Expired || record.Stale:
			state.Archived = append(state.Archived, cloneBatchRecord(record))
			result.Records = append(result.Records, BatchRecordResult{
				RecordID: record.ID, BusinessKey: key, Outcome: BatchArchivedExpired,
				Reason: "过期或陈旧结果仅留档，不参与当前结论",
			})
		case state.Confirmed:
			state.Archived = append(state.Archived, cloneBatchRecord(record))
			result.Records = append(result.Records, BatchRecordResult{
				RecordID: record.ID, BusinessKey: key, Outcome: BatchArchivedAfterConfirmation,
				Reason: "该业务编号已最终确认，后到响应只能留档",
			})
		case record.Final:
			if state.CurrentRecord != nil && !state.Confirmed {
				state.Archived = append(state.Archived, cloneBatchRecord(*state.CurrentRecord))
			}
			current := cloneBatchRecord(record)
			state.CurrentRecord = &current
			state.RecordID = record.ID
			state.SourceID = record.SourceID
			state.SourceVersion = record.SourceVersion
			state.Confirmed = true
			state.AppliedAt = now
			result.Records = append(result.Records, BatchRecordResult{
				RecordID: record.ID, BusinessKey: key, Outcome: BatchConfirmed,
				Applied: true, Confirmed: true,
				Reason: "最终确认具有最高优先级",
			})
		default:
			if state.CurrentRecord != nil {
				state.Archived = append(state.Archived, cloneBatchRecord(*state.CurrentRecord))
			}
			current := cloneBatchRecord(record)
			state.CurrentRecord = &current
			state.RecordID = record.ID
			state.SourceID = record.SourceID
			state.SourceVersion = record.SourceVersion
			state.Confirmed = false
			state.AppliedAt = now
			result.Records = append(result.Records, BatchRecordResult{
				RecordID: record.ID, BusinessKey: key, Outcome: BatchApplied,
				Applied: true,
				Reason:  "结果已应用，等待最终确认",
			})
		}
		s.history = append(s.history, s.historyEventLocked(
			"", "batch_record_processed", "", "", record.SourceID,
			fmt.Sprintf("业务编号 %s 的批量记录 %s 已处理", key, record.ID),
		))
	}
	keys := make([]string, 0, len(s.batchStates))
	for key := range s.batchStates {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		result.States = append(result.States, cloneBatchState(s.batchStates[key]))
	}
	return result, nil
}

func (s *Service) GetBatchState(businessKey string) (*BatchState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.batchStates[strings.TrimSpace(businessKey)]
	if !ok {
		return nil, notFoundError(fmt.Errorf("%w: batch state for %s", ErrNotFound, businessKey))
	}
	cloned := cloneBatchState(state)
	return &cloned, nil
}
