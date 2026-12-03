package research

import (
	"fmt"
)

// DeleteSource soft-deletes a source. The record remains addressable, and all
// conclusions that depend on evidence from the source are listed as affected.
func (s *Service) DeleteSource(sourceID string) (*InvalidationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	source, err := s.sourceLocked(sourceID)
	if err != nil {
		return nil, err
	}
	if source.Deleted {
		return nil, sourceDeletedError(fmt.Errorf("%w: source %s", ErrSourceDeleted, source.ID))
	}
	now := s.clock.Now()
	source.Deleted = true
	source.DeletedAt = &now

	var evidenceIDs []string
	for _, evidence := range s.evidences {
		if !evidence.Deleted && containsID(evidence.SourceIDs, source.ID) {
			evidenceIDs = append(evidenceIDs, evidence.ID)
		}
	}
	affected := s.invalidateReferencingEvidenceLocked(evidenceIDs, "source_deleted", source.ID)
	s.history = append(s.history, s.historyEventLocked(
		"", "source_deleted", "", "", source.ID,
		fmt.Sprintf("来源对象软删除，%d 条结论进入待复核", len(affected)),
	))
	return &InvalidationResult{
		SourceID: source.ID, AffectedConclusionIDs: affectedIDs(affected),
		AffectedConclusions: affected, OccurredAt: now,
	}, nil
}
