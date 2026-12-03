package research

import (
	"fmt"
	"sort"
	"strings"
)

func (s *Service) CreateConclusion(input ConclusionInput) (*Conclusion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	study, err := s.studyLocked(strings.TrimSpace(input.StudyID))
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(input.Text)
	if text == "" {
		return nil, validationError(fmt.Errorf("%w: conclusion text is required", ErrValidation))
	}
	ids := append([]string(nil), input.EvidenceIDs...)
	if evidenceID := strings.TrimSpace(input.EvidenceID); evidenceID != "" {
		ids = append([]string{evidenceID}, ids...)
	}
	evidenceIDs, err := s.validateEvidenceIDsLocked(ids)
	if err != nil {
		return nil, err
	}
	s.conclusionSeq++
	now := s.clock.Now()
	conclusion := &Conclusion{
		ID: fmt.Sprintf("CON-%03d", s.conclusionSeq), StudyID: study.ID,
		Text: text, EvidenceIDs: evidenceIDs, Status: ConclusionPendingReview,
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	s.conclusions[conclusion.ID] = conclusion
	s.history = append(s.history, s.historyEventLocked(
		study.ID, "conclusion_created", conclusion.ID, "", "",
		fmt.Sprintf("结论创建，关联 %d 项证据，等待人工确认", len(evidenceIDs)),
	))
	return cloneConclusion(conclusion), nil
}

func (s *Service) AttachEvidence(conclusionID string, input AttachEvidenceInput) (*Conclusion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conclusion, err := s.conclusionLocked(conclusionID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.evidenceLocked(strings.TrimSpace(input.EvidenceID))
	if err != nil {
		return nil, err
	}
	if evidence.Deleted {
		return nil, evidenceDeletedError(fmt.Errorf("%w: %s", ErrEvidenceDeleted, evidence.ID))
	}
	if containsID(conclusion.EvidenceIDs, evidence.ID) {
		return cloneConclusion(conclusion), nil
	}
	conclusion.EvidenceIDs = appendUnique(conclusion.EvidenceIDs, evidence.ID)
	conclusion.Status = ConclusionPendingReview
	conclusion.ConfirmedAt = nil
	conclusion.ConfirmedBy = ""
	conclusion.Version++
	conclusion.UpdatedAt = s.clock.Now()
	s.history = append(s.history, s.historyEventLocked(
		conclusion.StudyID, "evidence_attached", conclusion.ID, evidence.ID, "",
		"新增证据仅建立引用，结论保持待复核",
	))
	return cloneConclusion(conclusion), nil
}

func (s *Service) ConfirmConclusion(conclusionID string, input ConfirmConclusionInput) (*Conclusion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conclusion, err := s.conclusionLocked(conclusionID)
	if err != nil {
		return nil, err
	}
	active := 0
	for _, evidenceID := range conclusion.EvidenceIDs {
		evidence := s.evidences[evidenceID]
		if evidence != nil && !evidence.Deleted {
			active++
		}
	}
	if active == 0 {
		return nil, noEvidenceError(fmt.Errorf("%w: conclusion %s", ErrNoEvidence, conclusion.ID))
	}
	if conclusion.Status == ConclusionConfirmed {
		return cloneConclusion(conclusion), nil
	}
	now := s.clock.Now()
	reviewer := strings.TrimSpace(input.Reviewer)
	if reviewer == "" {
		reviewer = "reviewer"
	}
	conclusion.Status = ConclusionConfirmed
	conclusion.ConfirmedAt = &now
	conclusion.ConfirmedBy = reviewer
	conclusion.Version++
	conclusion.UpdatedAt = now
	s.history = append(s.history, s.historyEventLocked(
		conclusion.StudyID, "conclusion_confirmed", conclusion.ID, "", "",
		"结论经人工显式确认",
	))
	return cloneConclusion(conclusion), nil
}

func (s *Service) GetConclusion(id string) (*Conclusion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conclusion, err := s.conclusionLocked(id)
	if err != nil {
		return nil, err
	}
	return cloneConclusion(conclusion), nil
}

func (s *Service) ListConclusions(studyID string) ([]Conclusion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	study, err := s.studyLocked(studyID)
	if err != nil {
		return nil, err
	}
	var out []Conclusion
	for _, conclusion := range s.conclusions {
		if conclusion.StudyID == study.ID {
			out = append(out, *cloneConclusion(conclusion))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (s *Service) validateEvidenceIDsLocked(ids []string) ([]string, error) {
	var out []string
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		evidence, err := s.evidenceLocked(id)
		if err != nil {
			return nil, err
		}
		if evidence.Deleted {
			return nil, evidenceDeletedError(fmt.Errorf("%w: %s", ErrEvidenceDeleted, id))
		}
		out = appendUnique(out, id)
	}
	return out, nil
}

func (s *Service) conclusionLocked(id string) (*Conclusion, error) {
	conclusion, ok := s.conclusions[id]
	if !ok {
		return nil, notFoundError(fmt.Errorf("%w: conclusion %s", ErrNotFound, id))
	}
	return conclusion, nil
}
