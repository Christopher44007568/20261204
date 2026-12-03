package store

import (
	"fmt"

	"pubcheck/internal/domain"
)

var validCheckTypes = map[string]bool{
	domain.CheckCopyright:   true,
	domain.CheckLink:        true,
	domain.CheckSensitive:   true,
	domain.CheckReleaseNote: true,
}

// RunChecks executes one check type and replaces matching checks by their
// deterministic IDs. Invalidated checks of other types stay untouched.
func (s *Store) RunChecks(docID, checkType string) ([]domain.Check, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	if !validCheckTypes[checkType] {
		return nil, fmt.Errorf("unknown check type: %s", checkType)
	}
	fresh := s.engine.Run(doc, checkType)
	freshByID := make(map[string]domain.Check, len(fresh))
	for _, check := range fresh {
		freshByID[check.ID] = check
	}
	merged := make([]domain.Check, 0, len(doc.Checks)+len(fresh))
	handled := make(map[string]bool)
	for _, existing := range doc.Checks {
		if existing.Type != checkType {
			merged = append(merged, existing)
			continue
		}
		if replacement, ok := freshByID[existing.ID]; ok {
			merged = append(merged, replacement)
			handled[existing.ID] = true
		}
	}
	for _, check := range fresh {
		if !handled[check.ID] {
			merged = append(merged, check)
		}
	}
	doc.Checks = merged
	return cloneChecks(fresh), nil
}

// ConfirmFinding marks a copyright or sensitive check as manually confirmed.
// The confirmed findings become the retained basis.
func (s *Store) ConfirmFinding(docID, checkID string) (*domain.Check, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	for index := range doc.Checks {
		check := &doc.Checks[index]
		if check.ID != checkID {
			continue
		}
		if check.Type != domain.CheckCopyright && check.Type != domain.CheckSensitive {
			return nil, fmt.Errorf("%w: %s", ErrConfirmDenied, check.Type)
		}
		check.Status = domain.StatusPassed
		check.CheckedAt = s.clock().UTC()
		check.RetainedEvidence = &domain.RetainedEvidence{
			Findings:   append([]domain.Finding(nil), check.Findings...),
			Reason:     "manually confirmed by reviewer",
			RetainedAt: check.CheckedAt,
		}
		copied := *check
		return &copied, nil
	}
	return nil, ErrNotFound
}
