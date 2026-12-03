package research

import (
	"fmt"
	"sort"
	"time"
)

func (s *Service) ExportReport(studyID string) (*Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	study, err := s.studyLocked(studyID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	report := &Report{
		StudyID: study.ID, BusinessKey: study.BusinessKey,
		GeneratedAt: now, Conclusions: []ReportConclusion{},
	}
	var conclusions []*Conclusion
	for _, conclusion := range s.conclusions {
		if conclusion.StudyID == study.ID {
			conclusions = append(conclusions, conclusion)
		}
	}
	sort.Slice(conclusions, func(i, j int) bool {
		if conclusions[i].CreatedAt.Equal(conclusions[j].CreatedAt) {
			return conclusions[i].ID < conclusions[j].ID
		}
		return conclusions[i].CreatedAt.Before(conclusions[j].CreatedAt)
	})
	for _, conclusion := range conclusions {
		item := ReportConclusion{
			ID: conclusion.ID, Text: conclusion.Text, Status: conclusion.Status,
			ConfirmedAt: cloneTime(conclusion.ConfirmedAt),
			ConfirmedBy: conclusion.ConfirmedBy,
			Evidence:    []ReportEvidence{}, SourceChain: []SourceChainLink{},
		}
		for _, evidenceID := range conclusion.EvidenceIDs {
			evidence := s.evidences[evidenceID]
			if evidence == nil {
				continue
			}
			item.Evidence = append(item.Evidence, ReportEvidence{
				ID: evidence.ID, Observation: evidence.Observation,
				ObservedAt: evidence.ObservedAt, Freshness: evidence.Freshness,
				Deleted:   evidence.Deleted,
				SourceIDs: append([]string(nil), evidence.SourceIDs...),
			})
			for _, sourceID := range evidence.SourceIDs {
				source := s.sources[sourceID]
				link := SourceChainLink{
					EvidenceID: evidence.ID, Observation: evidence.Observation,
					SourceID: sourceID,
				}
				if snapshot, ok := evidenceSourceSnapshot(evidence, sourceID); ok {
					link.BusinessKey = snapshot.BusinessKey
					link.Title = snapshot.Title
					link.Locator = snapshot.Locator
					link.Version = snapshot.Version
					link.Metadata = cloneMap(snapshot.Metadata)
					link.CapturedAt = snapshot.CapturedAt
				} else if source != nil {
					link.BusinessKey = source.BusinessKey
					link.Title = source.Title
					link.Locator = source.Locator
					link.Version = source.Version
					link.Metadata = cloneMap(source.Metadata)
					link.CapturedAt = source.CapturedAt
				}
				if source != nil {
					link.Deleted = source.Deleted
				}
				item.SourceChain = append(item.SourceChain, link)
			}
		}
		report.Conclusions = append(report.Conclusions, item)
	}
	return report, nil
}

func (s *Service) ExportReportForBusinessKey(businessKey string) (*Report, error) {
	s.mu.Lock()
	if id, ok := s.studyByKey[businessKey]; ok {
		studyID := id
		s.mu.Unlock()
		return s.ExportReport(studyID)
	}
	s.mu.Unlock()
	return nil, notFoundError(fmt.Errorf("%w: study businessKey %s", ErrNotFound, businessKey))
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
