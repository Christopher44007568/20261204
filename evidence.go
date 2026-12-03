package research

import (
	"fmt"
	"sort"
	"strings"
)

func (s *Service) AddEvidence(input AddEvidenceInput) (*Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	study, err := s.studyLocked(strings.TrimSpace(input.StudyID))
	if err != nil {
		s.recordFailureLocked(input, err, nil)
		return nil, err
	}
	sourceIDs, snapshots, primary, err := s.resolveEvidenceSourcesLocked(input)
	if err != nil {
		s.recordFailureLocked(input, err, primary)
		return nil, err
	}
	if len(sourceIDs) == 0 {
		err = validationError(fmt.Errorf("%w: at least one source is required", ErrValidation))
		s.recordFailureLocked(input, err, primary)
		return nil, err
	}

	observation := strings.TrimSpace(input.Observation)
	if observation == "" {
		return nil, validationError(fmt.Errorf("%w: observation is required", ErrValidation))
	}
	observedAt := input.ObservedAt
	if observedAt.IsZero() {
		observedAt = s.clock.Now()
	}
	freshness := input.Freshness
	if freshness == "" {
		freshness = FreshnessFresh
	}
	if !freshness.Valid() {
		return nil, validationError(fmt.Errorf("%w: unknown freshness %q", ErrValidation, freshness))
	}
	hash := evidenceFingerprint(study.ID, observation, observedAt)
	now := s.clock.Now()

	if existingID, ok := s.evidenceByHash[hash]; ok {
		existing := s.evidences[existingID]
		if existing != nil && !existing.Deleted {
			changed := false
			for _, sourceID := range sourceIDs {
				if !containsID(existing.SourceIDs, sourceID) {
					existing.SourceIDs = append(existing.SourceIDs, sourceID)
					if snapshot, ok := snapshotForSource(snapshots, sourceID); ok {
						existing.Sources = append(existing.Sources, snapshot)
					}
					changed = true
				}
			}
			freshnessChanged := false
			if existing.Freshness != freshness {
				existing.Freshness = freshness
				existing.FreshnessChangedAt = now
				freshnessChanged = true
				changed = true
			}
			if changed {
				existing.CapturedAt = now
				s.history = append(s.history, s.historyEventLocked(
					study.ID, "evidence_merged", "", existing.ID, "",
					fmt.Sprintf("重复证据合并来源集合，共 %d 个来源", len(existing.SourceIDs)),
				))
				s.invalidateReferencingEvidenceLocked([]string{existing.ID}, "evidence_changed", "")
			}
			if freshnessChanged {
				s.history = append(s.history, s.historyEventLocked(
					study.ID, "evidence_freshness_changed", "", existing.ID, "",
					fmt.Sprintf("证据新鲜度更新为 %s", freshness),
				))
			}
			return cloneEvidence(existing), nil
		}
	}

	s.evidenceSeq++
	id := fmt.Sprintf("EV-%03d", s.evidenceSeq)
	evidence := &Evidence{
		ID: id, StudyID: study.ID, Observation: observation,
		SourceIDs: append([]string(nil), sourceIDs...), Sources: cloneSourceSnapshots(snapshots),
		ObservedAt: observedAt,
		CapturedAt: now, Freshness: freshness, FreshnessChangedAt: now,
		ContentHash: hash,
	}
	s.evidences[id] = evidence
	s.evidenceByHash[hash] = id
	s.history = append(s.history, s.historyEventLocked(
		study.ID, "evidence_added", "", id, "",
		fmt.Sprintf("采集观察，来源 %d 个，新鲜度 %s", len(sourceIDs), freshness),
	))
	return cloneEvidence(evidence), nil
}

func snapshotForSource(snapshots []SourceSnapshot, sourceID string) (SourceSnapshot, bool) {
	for _, snapshot := range snapshots {
		if snapshot.ID == sourceID {
			return snapshot, true
		}
	}
	return SourceSnapshot{}, false
}

func evidenceSourceSnapshot(evidence *Evidence, sourceID string) (SourceSnapshot, bool) {
	return snapshotForSource(evidence.Sources, sourceID)
}

func (s *Service) resolveEvidenceSourcesLocked(input AddEvidenceInput) ([]string, []SourceSnapshot, *Source, error) {
	var ids []string
	var snapshots []SourceSnapshot
	var primary *Source
	if sourceID := strings.TrimSpace(input.SourceID); sourceID != "" {
		input.SourceIDs = append([]string{sourceID}, input.SourceIDs...)
	}
	for _, idOrKey := range input.SourceIDs {
		src, err := s.sourceLocked(strings.TrimSpace(idOrKey))
		if err != nil {
			return nil, snapshots, primary, err
		}
		if primary == nil {
			primary = src
		}
		if src.Deleted {
			return nil, snapshots, src, sourceDeletedError(fmt.Errorf("%w: source %s", ErrSourceDeleted, src.ID))
		}
		ids = appendUnique(ids, src.ID)
		snapshots = append(snapshots, sourceSnapshot(src))
	}
	for _, sourceInput := range input.Sources {
		var existing *Source
		if id := strings.TrimSpace(sourceInput.ID); id != "" {
			existing = s.sources[id]
		}
		if existing == nil {
			if key := strings.TrimSpace(sourceInput.BusinessKey); key != "" {
				if id, ok := s.sourceByKey[key]; ok {
					existing = s.sources[id]
				}
			}
		}
		if existing != nil {
			if primary == nil {
				primary = existing
			}
			if existing.Deleted {
				return nil, snapshots, existing, sourceDeletedError(fmt.Errorf("%w: source %s", ErrSourceDeleted, existing.ID))
			}
			ids = appendUnique(ids, existing.ID)
			snapshots = append(snapshots, sourceSnapshot(existing))
			continue
		}
		if strings.TrimSpace(sourceInput.ID) == "" && strings.TrimSpace(sourceInput.BusinessKey) == "" {
			return nil, snapshots, primary, validationError(fmt.Errorf("%w: source id or businessKey is required", ErrValidation))
		}
		src, err := s.addSourceLocked(sourceInput)
		if err != nil {
			return nil, snapshots, primary, err
		}
		registered := s.sources[src.ID]
		if primary == nil {
			primary = registered
		}
		ids = appendUnique(ids, src.ID)
		snapshots = append(snapshots, sourceSnapshot(registered))
	}
	return ids, snapshots, primary, nil
}

func sourceSnapshot(src *Source) SourceSnapshot {
	return SourceSnapshot{
		ID: src.ID, BusinessKey: src.BusinessKey, Title: src.Title,
		Locator: src.Locator, Version: src.Version, Metadata: cloneMap(src.Metadata),
		CapturedAt: src.CapturedAt, Deleted: src.Deleted,
	}
}

func (s *Service) recordFailureLocked(input AddEvidenceInput, cause error, source *Source) {
	code := ErrorCode(cause)
	if code == "" {
		code = "COLLECTION_FAILED"
	}
	snapshot := SourceSnapshot{}
	if source != nil {
		snapshot = sourceSnapshot(source)
	} else if firstID := firstSourceID(input); firstID != "" {
		idOrKey := firstID
		registered := s.sources[idOrKey]
		if registered == nil {
			if id, ok := s.sourceByKey[idOrKey]; ok {
				registered = s.sources[id]
			}
		}
		if registered != nil {
			snapshot = sourceSnapshot(registered)
		} else {
			snapshot = SourceSnapshot{ID: idOrKey}
		}
	} else if len(input.Sources) > 0 {
		first := input.Sources[0]
		snapshot = SourceSnapshot{
			ID: first.ID, BusinessKey: first.BusinessKey, Title: first.Title,
			Locator: first.Locator, Version: first.Version,
			Metadata: cloneMap(first.Metadata), CapturedAt: s.clock.Now(),
		}
	}
	key := snapshot.BusinessKey
	if key == "" {
		key = snapshot.ID
	}
	s.failureSeq++
	s.failures = append(s.failures, CollectionFailure{
		ID: fmt.Sprintf("FAIL-%03d", s.failureSeq), BusinessKey: key,
		StudyID: input.StudyID, InputSource: snapshot,
		SourceID: snapshot.ID, SourceVersion: snapshot.Version,
		ErrorCode: code, Message: cause.Error(), OccurredAt: s.clock.Now(),
	})
}

func firstSourceID(input AddEvidenceInput) string {
	if id := strings.TrimSpace(input.SourceID); id != "" {
		return id
	}
	if len(input.SourceIDs) > 0 {
		return strings.TrimSpace(input.SourceIDs[0])
	}
	return ""
}

func (s *Service) RemoveEvidence(evidenceID string) (*InvalidationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	evidence, err := s.evidenceLocked(evidenceID)
	if err != nil {
		return nil, err
	}
	if evidence.Deleted {
		return nil, evidenceDeletedError(fmt.Errorf("%w: %s", ErrEvidenceDeleted, evidenceID))
	}
	now := s.clock.Now()
	evidence.Deleted = true
	evidence.DeletedAt = &now
	affected := s.invalidateReferencingEvidenceLocked([]string{evidence.ID}, "evidence_deleted", "")
	s.history = append(s.history, s.historyEventLocked(
		evidence.StudyID, "evidence_removed", "", evidence.ID, "",
		fmt.Sprintf("共享证据已软删除，%d 条结论进入待复核", len(affected)),
	))
	return &InvalidationResult{
		EvidenceID:            evidence.ID,
		AffectedConclusionIDs: affectedIDs(affected),
		AffectedConclusions:   affected, OccurredAt: now,
	}, nil
}

func (s *Service) SetEvidenceFreshness(evidenceID string, freshness Freshness) (*InvalidationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !freshness.Valid() {
		return nil, validationError(fmt.Errorf("%w: unknown freshness %q", ErrValidation, freshness))
	}
	evidence, err := s.evidenceLocked(evidenceID)
	if err != nil {
		return nil, err
	}
	if evidence.Deleted {
		return nil, evidenceDeletedError(fmt.Errorf("%w: %s", ErrEvidenceDeleted, evidenceID))
	}
	now := s.clock.Now()
	affected := []AffectedConclusion{}
	if evidence.Freshness != freshness {
		evidence.Freshness = freshness
		evidence.FreshnessChangedAt = now
		affected = s.invalidateReferencingEvidenceLocked([]string{evidence.ID}, "freshness_changed", "")
		s.history = append(s.history, s.historyEventLocked(
			evidence.StudyID, "evidence_freshness_changed", "", evidence.ID, "",
			fmt.Sprintf("新鲜度变为 %s，%d 条结论进入待复核", freshness, len(affected)),
		))
	}
	return &InvalidationResult{
		EvidenceID: evidence.ID, Freshness: freshness,
		AffectedConclusionIDs: affectedIDs(affected),
		AffectedConclusions:   affected, OccurredAt: now,
	}, nil
}

func (s *Service) GetEvidence(id string) (*Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	evidence, err := s.evidenceLocked(id)
	if err != nil {
		return nil, err
	}
	return cloneEvidence(evidence), nil
}

func (s *Service) evidenceLocked(id string) (*Evidence, error) {
	evidence, ok := s.evidences[id]
	if !ok {
		return nil, notFoundError(fmt.Errorf("%w: evidence %s", ErrNotFound, id))
	}
	return evidence, nil
}

func (s *Service) invalidateReferencingEvidenceLocked(evidenceIDs []string, action, sourceID string) []AffectedConclusion {
	now := s.clock.Now()
	var affected []AffectedConclusion
	for _, conclusion := range s.conclusions {
		if !containsAny(conclusion.EvidenceIDs, evidenceIDs) {
			continue
		}
		conclusion.Status = ConclusionPendingReview
		conclusion.ConfirmedAt = nil
		conclusion.ConfirmedBy = ""
		conclusion.Version++
		conclusion.UpdatedAt = now
		affected = append(affected, AffectedConclusion{
			ID: conclusion.ID, StudyID: conclusion.StudyID,
			Text: conclusion.Text, Status: conclusion.Status,
		})
		s.history = append(s.history, s.historyEventLocked(
			conclusion.StudyID, action, conclusion.ID, strings.Join(sortedIDs(evidenceIDs), ","), sourceID,
			"依赖证据变化，结论退回待复核",
		))
	}
	sort.Slice(affected, func(i, j int) bool { return affected[i].ID < affected[j].ID })
	return affected
}

func affectedIDs(affected []AffectedConclusion) []string {
	ids := make([]string, 0, len(affected))
	for _, item := range affected {
		ids = append(ids, item.ID)
	}
	return ids
}

func containsAny(values, targets []string) bool {
	for _, target := range targets {
		if containsID(values, target) {
			return true
		}
	}
	return false
}
