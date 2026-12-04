package embedgroup

// AddErrorCandidate records an error scenario for a run. The original request
// ID is preserved verbatim so the failing request remains traceable; duplicate
// candidates for the same request on the same run are rejected.
func (s *Service) AddErrorCandidate(runID, requestID, capability, code, message string) (*ErrorCandidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return nil, ErrRunNotFound
	}
	if s.candidates[runID][requestID] {
		return nil, ErrCandidateExists
	}

	candidate := &ErrorCandidate{
		ID:         s.nextID("cand"),
		RunID:      runID,
		RequestID:  requestID,
		Capability: capability,
		Code:       code,
		Message:    message,
		CreatedAt:  s.clock(),
	}
	run.Candidates = append(run.Candidates, candidate)
	s.candidates[runID][requestID] = true
	s.bumpVersion()
	run.Version = s.version
	return candidate, nil
}

// Candidates returns the error candidates attached to a run.
func (s *Service) Candidates(runID string) ([]*ErrorCandidate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	run, ok := s.runs[runID]
	if !ok {
		return nil, ErrRunNotFound
	}
	out := make([]*ErrorCandidate, len(run.Candidates))
	copy(out, run.Candidates)
	return out, nil
}
