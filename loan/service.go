package loan

import (
	"fmt"
	"sync"
	"time"
)

// Clock allows tests to control timestamps.
type Clock func() time.Time

// Downstream models the external systems the submit pipeline depends on
// (registry checks, risk scoring, approver routing, record persistence).
// The default implementation is a no-op; tests inject failures.
type Downstream interface {
	CheckRegistry(app *Application) error
	ScoreRisk(app *Application) error
	RouteCountersigns(app *Application) error
	PersistSubmission(app *Application) error
}

type noopDownstream struct{}

func (noopDownstream) CheckRegistry(*Application) error     { return nil }
func (noopDownstream) ScoreRisk(*Application) error         { return nil }
func (noopDownstream) RouteCountersigns(*Application) error { return nil }
func (noopDownstream) PersistSubmission(*Application) error { return nil }

// Service is the application-facing facade for the loan workflow.
type Service struct {
	repo  Repository
	rules *RuleBook
	now   Clock
	down  Downstream

	mu       sync.Mutex
	drafts   map[string]*Draft
	recovery *recoveryQueue
	idem     map[string]idemRecord
}

type idemRecord struct {
	status string
	app    *Application
	task   *RecoveryTask
	err    error
}

// NewService assembles a service with the default rule book and repository.
func NewService() *Service {
	return NewServiceWith(NewMemoryRepository(), DefaultRuleBook())
}

// NewServiceWith allows injecting storage and policy.
func NewServiceWith(repo Repository, rules *RuleBook) *Service {
	return &Service{
		repo:     repo,
		rules:    rules,
		now:      time.Now,
		down:     noopDownstream{},
		drafts:   map[string]*Draft{},
		recovery: newRecoveryQueue(),
		idem:     map[string]idemRecord{},
	}
}

// WithClock overrides time generation, primarily for tests.
func (s *Service) WithClock(c Clock) *Service { s.now = c; return s }

// WithDownstream injects external dependency behaviour.
func (s *Service) WithDownstream(d Downstream) *Service { s.down = d; return s }

func (s *Service) validateExhibit(e Exhibit) error {
	switch {
	case e.ID == "":
		return fmt.Errorf("%w: exhibit id is required", ErrValidation)
	case e.Title == "":
		return fmt.Errorf("%w: exhibit %q title is required", ErrValidation, e.ID)
	case !s.rules.knownCategory(e.Category):
		return fmt.Errorf("%w: unknown collection category %q", ErrValidation, e.Category)
	case len(e.Transports) == 0:
		return fmt.Errorf("%w: exhibit %q needs at least one transport mode", ErrValidation, e.ID)
	}
	for _, mode := range e.Transports {
		if !s.rules.knownTransport(mode) {
			return fmt.Errorf("%w: unknown transport mode %q", ErrValidation, mode)
		}
	}
	return nil
}

// CreateApplication opens a loan application containing its first exhibits.
func (s *Service) CreateApplication(id string, exhibits []Exhibit) (*Application, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: application id is required", ErrValidation)
	}
	if len(exhibits) == 0 {
		return nil, fmt.Errorf("%w: at least one exhibit is required", ErrValidation)
	}
	for _, exhibit := range exhibits {
		if err := s.validateExhibit(exhibit); err != nil {
			return nil, err
		}
	}
	app := &Application{ID: id, Version: 0, Status: StatusDraft, Exhibits: cloneExhibits(exhibits)}
	app.Materials, app.Countersigns = s.rules.recompute(app.Exhibits)
	app.UpdatedAt = s.now().UTC()
	if err := s.repo.Create(app); err != nil {
		return nil, err
	}
	return cloneApplication(app), nil
}

// GetApplication returns the current application snapshot.
func (s *Service) GetApplication(id string) (*Application, error) {
	return s.repo.Get(id)
}

// GetPayload returns the structured payload for exactly the requested
// application version. A mismatch is a conflict rather than a silent
// fallback, so callers never receive a fabricated or wrong-version body.
func (s *Service) GetPayload(id string, version int) (*Payload, error) {
	app, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	if app.Version != version {
		return nil, fmt.Errorf("%w: requested version %d, current version %d", ErrConflict, version, app.Version)
	}
	payload := BuildPayload(app, s.now())
	return &payload, nil
}

// AddExhibit adds one object and recomputes requirements. Only the newly
// relevant requirements appear; shared ones gain an additional source.
func (s *Service) AddExhibit(id string, baseVersion int, exhibit Exhibit) (*Application, error) {
	if err := s.validateExhibit(exhibit); err != nil {
		return nil, err
	}
	return s.repo.Commit(id, baseVersion, func(app *Application) error {
		if app.Status != StatusDraft {
			return fmt.Errorf("%w: exhibits can only change while the application is in draft", ErrState)
		}
		for _, existing := range app.Exhibits {
			if existing.ID == exhibit.ID {
				return fmt.Errorf("%w: exhibit %q", ErrDuplicateExhibit, exhibit.ID)
			}
		}
		app.Exhibits = append(app.Exhibits, exhibit)
		app.Materials, app.Countersigns = s.rules.recompute(app.Exhibits)
		return nil
	}, s.now())
}

// RemoveExhibit removes one object and recomputes requirements. Materials
// exclusive to the removed exhibit disappear; shared materials stay and
// simply lose that exhibit as a source.
func (s *Service) RemoveExhibit(id string, baseVersion int, exhibitID string) (*Application, error) {
	if exhibitID == "" {
		return nil, fmt.Errorf("%w: exhibit id is required", ErrValidation)
	}
	return s.repo.Commit(id, baseVersion, func(app *Application) error {
		if app.Status != StatusDraft {
			return fmt.Errorf("%w: exhibits can only change while the application is in draft", ErrState)
		}
		next := make([]Exhibit, 0, len(app.Exhibits))
		found := false
		for _, exhibit := range app.Exhibits {
			if exhibit.ID == exhibitID {
				found = true
				continue
			}
			next = append(next, exhibit)
		}
		if !found {
			return fmt.Errorf("%w: exhibit %q not in application", ErrNotFound, exhibitID)
		}
		app.Exhibits = next
		app.Materials, app.Countersigns = s.rules.recompute(app.Exhibits)
		return nil
	}, s.now())
}
