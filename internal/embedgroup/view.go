package embedgroup

// View builds the projection rendered by both host views. Because both views
// read the same monotonically increasing version and the same run list, they
// stay synchronized across every new execution round.
func (s *Service) View() *View {
	s.mu.RLock()
	defer s.mu.RUnlock()

	runs := make([]*Run, 0, len(s.runOrder))
	for _, id := range s.runOrder {
		runs = append(runs, s.runs[id])
	}
	drafts := make([]*Draft, 0, len(s.draftOrder))
	for _, id := range s.draftOrder {
		drafts = append(drafts, s.drafts[id])
	}
	return &View{
		Version:     s.version,
		ActiveRunID: s.activeRun,
		Runs:        runs,
		Drafts:      drafts,
	}
}

// Version returns the current shared version number.
func (s *Service) Version() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version
}
