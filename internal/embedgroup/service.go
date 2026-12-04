package embedgroup

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrRunNotFound     = errors.New("embed-group run not found")
	ErrDraftNotFound   = errors.New("draft not found")
	ErrNotDraftOwner   = errors.New("only the draft owner may continue this draft")
	ErrCandidateExists = errors.New("error candidate already exists for request")
)

// Service coordinates execution rounds, the two synchronized views, error
// candidates and ownership-tagged drafts for the embedded-group step.
type Service struct {
	mu sync.RWMutex

	clock func() time.Time
	seq   int64

	version    int
	round      int
	activeRun  string
	runs       map[string]*Run
	runOrder   []string
	candidates map[string]map[string]bool
	drafts     map[string]*Draft
	draftOrder []string
}

// New builds an embed-group Service.
func New() *Service {
	return &Service{
		clock:      func() time.Time { return time.Now().UTC() },
		runs:       map[string]*Run{},
		candidates: map[string]map[string]bool{},
		drafts:     map[string]*Draft{},
	}
}

func (s *Service) nextID(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s_%d", prefix, s.seq)
}

func (s *Service) bumpVersion() {
	s.version++
}

// StartRun begins a new execution round. The new run has an independent
// identity: a fresh run ID and an incremented round, never reusing a prior one.
func (s *Service) StartRun(initial map[string]any) *Run {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.round++
	run := &Run{
		ID:         s.nextID("run"),
		Round:      s.round,
		Status:     RunRunning,
		Version:    s.version + 1,
		State:      cloneState(initial),
		Candidates: []*ErrorCandidate{},
		StartedAt:  s.clock(),
	}
	s.runs[run.ID] = run
	s.runOrder = append(s.runOrder, run.ID)
	s.candidates[run.ID] = map[string]bool{}
	s.activeRun = run.ID
	s.bumpVersion()
	run.Version = s.version
	return run
}

// UpdateState mutates the shared state of a run and advances the version,
// which both views observe together.
func (s *Service) UpdateState(runID string, patch map[string]any) (*Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return nil, ErrRunNotFound
	}
	if run.State == nil {
		run.State = map[string]any{}
	}
	for key, value := range patch {
		run.State[key] = value
	}
	s.bumpVersion()
	run.Version = s.version
	return run, nil
}

// FinishRun closes a running round.
func (s *Service) FinishRun(runID string) (*Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return nil, ErrRunNotFound
	}
	run.Status = RunDone
	run.FinishedAt = s.clock()
	s.bumpVersion()
	run.Version = s.version
	return run, nil
}

// GetRun returns one run by ID.
func (s *Service) GetRun(runID string) (*Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run, ok := s.runs[runID]
	if !ok {
		return nil, ErrRunNotFound
	}
	return run, nil
}

func cloneState(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
