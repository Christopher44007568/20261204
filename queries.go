package research

import (
	"fmt"
	"sort"
	"strings"
)

func (s *Service) FindStudyByBusinessKey(businessKey string) (*Study, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.studyByKey[strings.TrimSpace(businessKey)]
	if !ok {
		return nil, notFoundError(fmt.Errorf("%w: study businessKey %s", ErrNotFound, businessKey))
	}
	return cloneStudy(s.studies[id]), nil
}

func (s *Service) ListStudies() []Study {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Study, 0, len(s.studies))
	for _, study := range s.studies {
		out = append(out, *cloneStudy(study))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func (s *Service) ListSources() []Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Source, 0, len(s.sources))
	for _, source := range s.sources {
		out = append(out, *cloneSource(source))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) ListEvidence(studyID string) ([]Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	study, err := s.studyLocked(studyID)
	if err != nil {
		return nil, err
	}
	var out []Evidence
	for _, evidence := range s.evidences {
		if evidence.StudyID == study.ID {
			out = append(out, *cloneEvidence(evidence))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ObservedAt.Equal(out[j].ObservedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].ObservedAt.Before(out[j].ObservedAt)
	})
	return out, nil
}

func (s *Service) ListHistory(studyID string) []HistoryEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	resolved := strings.TrimSpace(studyID)
	if id, ok := s.studyByKey[resolved]; ok {
		resolved = id
	}
	var out []HistoryEvent
	for _, event := range s.history {
		if resolved == "" || event.StudyID == resolved {
			out = append(out, event)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OccurredAt.Equal(out[j].OccurredAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].OccurredAt.Before(out[j].OccurredAt)
	})
	return out
}
