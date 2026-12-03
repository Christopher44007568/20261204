package store

import (
	"fmt"
	"os"
	"time"

	"pubcheck/internal/domain"
)

// UpdateBlock changes one block. Only checks whose location points at that
// block are invalidated; checks anchored elsewhere keep their status.
// Copyright and sensitive checks retain their confirmed evidence.
func (s *Store) UpdateBlock(docID, blockID, content string) (*domain.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	index := -1
	for candidate := range doc.Blocks {
		if doc.Blocks[candidate].ID == blockID {
			index = candidate
			break
		}
	}
	if index < 0 {
		return nil, ErrNotFound
	}
	newFingerprint := domain.BlockFingerprint(doc.Blocks[index].Kind, content)
	if newFingerprint == doc.Blocks[index].Fingerprint {
		return cloneDocument(doc), nil
	}
	now := s.clock().UTC()
	doc.Blocks[index].Content = content
	doc.Blocks[index].Fingerprint = newFingerprint
	doc.Blocks[index].UpdatedAt = now
	doc.Version++
	doc.UpdatedAt = now
	s.invalidateBlockChecks(doc, blockID, now)
	s.refreshFingerprint(doc)
	s.markPackagesStale(doc, fmt.Sprintf("block %s changed", blockID))
	return cloneDocument(doc), nil
}

// UpdateReleaseNote edits the version note and always recomputes its digest
// and the document version fingerprint.
func (s *Store) UpdateReleaseNote(docID, version, date, summary string) (*domain.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	doc.ReleaseNote.Version = version
	doc.ReleaseNote.Date = date
	doc.ReleaseNote.Summary = summary
	doc.ReleaseNote.Digest = domain.ReleaseDigest(version, date, summary)
	now := s.clock().UTC()
	doc.ReleaseNote.UpdatedAt = now
	for index := range doc.Checks {
		if doc.Checks[index].Type == domain.CheckReleaseNote &&
			doc.Checks[index].Status != domain.StatusInvalidated {
			s.invalidateCheck(&doc.Checks[index], "release note edited", now, false)
		}
	}
	doc.Version++
	doc.UpdatedAt = now
	s.refreshFingerprint(doc)
	s.markPackagesStale(doc, "release note edited")
	return cloneDocument(doc), nil
}

func (s *Store) invalidateBlockChecks(doc *domain.Document, blockID string, now time.Time) {
	for index := range doc.Checks {
		check := &doc.Checks[index]
		if check.Location.BlockID != blockID {
			continue
		}
		if check.Status == domain.StatusInvalidated {
			continue
		}
		retain := check.Type == domain.CheckCopyright || check.Type == domain.CheckSensitive
		s.invalidateCheck(check, "content changed at referenced location", now, retain)
	}
}

func (s *Store) invalidateCheck(check *domain.Check, reason string, now time.Time, retainEvidence bool) {
	if retainEvidence && (check.Type == domain.CheckCopyright || check.Type == domain.CheckSensitive) {
		check.RetainedEvidence = &domain.RetainedEvidence{
			Findings:   append([]domain.Finding(nil), check.Findings...),
			Reason:     reason,
			RetainedAt: now,
		}
	}
	check.Status = domain.StatusInvalidated
}

func (s *Store) refreshFingerprint(doc *domain.Document) {
	doc.Fingerprint = domain.DocumentFingerprint(doc.Blocks, doc.ReleaseNote)
}

func (s *Store) markPackagesStale(doc *domain.Document, reason string) {
	for index := range doc.Packages {
		if doc.Packages[index].Status == domain.PackagePublished ||
			doc.Packages[index].Status == domain.PackageStaged {
			if doc.Packages[index].ExportPath != "" {
				_ = os.Remove(doc.Packages[index].ExportPath)
			}
			doc.Packages[index].Status = domain.PackageStale
			doc.Packages[index].FailureReason = reason + "; fingerprint no longer matches final content"
		}
	}
}
