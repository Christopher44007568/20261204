package research

import (
	"fmt"
	"sort"
	"strings"
)

func (s *Service) PutResponseSample(sample ResponseSample) (*ResponseSample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.TrimSpace(sample.BusinessKey)
	if key == "" {
		return nil, validationError(fmt.Errorf("%w: businessKey is required", ErrValidation))
	}
	if sample.ReceivedAt.IsZero() {
		sample.ReceivedAt = s.clock.Now()
	}
	sample.BusinessKey = key
	samples := cloneSample(&sample)
	s.samples[key] = samples
	s.history = append(s.history, s.historyEventLocked(
		"", "sample_stored", "", "", sample.SourceID,
		fmt.Sprintf("业务编号 %s 样例已登记，来源版本 %s", key, sample.SourceVersion),
	))
	return cloneSample(samples), nil
}

// SampleByBusinessKey locates a response sample using the external business
// number, never the internal source ID.
func (s *Service) SampleByBusinessKey(businessKey string) (*ResponseSample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.TrimSpace(businessKey)
	sample, ok := s.samples[key]
	if !ok {
		return nil, notFoundError(fmt.Errorf("%w: sample for businessKey %s", ErrNotFound, key))
	}
	return cloneSample(sample), nil
}

func (s *Service) CollectEvidence(input AddEvidenceInput) (*Evidence, error) {
	return s.AddEvidence(input)
}

func (s *Service) ListCollectionFailures(businessKey string) []CollectionFailure {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.TrimSpace(businessKey)
	var out []CollectionFailure
	for _, failure := range s.failures {
		if key == "" || failure.BusinessKey == key || failure.InputSource.BusinessKey == key {
			out = append(out, cloneCollectionFailure(failure))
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

func (s *Service) GetCollectionFailure(id string) (*CollectionFailure, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, failure := range s.failures {
		if failure.ID == id {
			cloned := cloneCollectionFailure(failure)
			return &cloned, nil
		}
	}
	return nil, notFoundError(fmt.Errorf("%w: collection failure %s", ErrNotFound, id))
}

func cloneCollectionFailure(in CollectionFailure) CollectionFailure {
	out := in
	out.InputSource.Metadata = cloneMap(in.InputSource.Metadata)
	return out
}
