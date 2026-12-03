package screening

import (
	"errors"
	"sort"
	"sync"
	"time"
)

// Storage errors.
var (
	ErrNotFound     = errors.New("resource not found")
	ErrImmutable    = errors.New("resource is immutable")
	ErrConflict     = errors.New("conflicting update")
	ErrInvalidInput = errors.New("invalid input")
)

// Application is one screening case with versioned fields.
type Application struct {
	ID           string            `json:"id"`
	Fields       ApplicationFields `json:"fields"`
	FieldVersion map[string]int    `json:"field_versions"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// Store is the in-memory persistence boundary. All access is mutex guarded.
type Store struct {
	mu           sync.RWMutex
	apps         map[string]*Application
	exceptions   map[string][]ManualException
	runs         map[string]*ScreeningRun
	materialBlob map[string][]byte
}

// NewStore constructs an empty store.
func NewStore() *Store {
	return &Store{
		apps:         map[string]*Application{},
		exceptions:   map[string][]ManualException{},
		runs:         map[string]*ScreeningRun{},
		materialBlob: map[string][]byte{},
	}
}

// CreateApplication stores a new application.
func (s *Store) CreateApplication(app *Application) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if app.FieldVersion == nil {
		app.FieldVersion = map[string]int{}
	}
	if app.Fields.Materials == nil {
		app.Fields.Materials = map[string]Material{}
	}
	s.apps[app.ID] = app
}

// GetApplication returns a deep copy so callers cannot mutate stored state.
func (s *Store) GetApplication(id string) (Application, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	app, ok := s.apps[id]
	if !ok {
		return Application{}, ErrNotFound
	}
	return cloneApplication(app), nil
}

// ListApplications returns stored applications ordered by ID.
func (s *Store) ListApplications() []Application {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.apps))
	for id := range s.apps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Application, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneApplication(s.apps[id]))
	}
	return out
}

// UpdateFields applies a field patch under the lock and returns the touched
// field names plus the updated application copy.
func (s *Store) UpdateFields(id string, patch FieldPatch) (Application, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.apps[id]
	if !ok {
		return Application{}, nil, ErrNotFound
	}
	changed, err := patch.Apply(&app.Fields)
	if err != nil {
		return Application{}, nil, err
	}
	now := time.Now().UTC()
	for _, field := range changed {
		app.FieldVersion[field]++
	}
	app.UpdatedAt = now
	return cloneApplication(app), changed, nil
}

// PutMaterial stores a material and its blob without touching any other
// field, so a region change can never remove uploaded materials.
func (s *Store) PutMaterial(appID string, mat Material, blob []byte) (Application, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.apps[appID]
	if !ok {
		return Application{}, ErrNotFound
	}
	app.Fields.Materials[mat.Type] = mat
	s.materialBlob[mat.ID] = blob
	app.FieldVersion[FieldMaterials]++
	app.UpdatedAt = time.Now().UTC()
	return cloneApplication(app), nil
}

// MaterialBlob returns the uploaded bytes of one material.
func (s *Store) MaterialBlob(materialID string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	blob, ok := s.materialBlob[materialID]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), blob...), nil
}

// AddException appends an exception for an application.
func (s *Store) AddException(appID string, exc ManualException) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exceptions[appID] = append(s.exceptions[appID], exc)
}

// ListExceptions returns all exceptions of an application.
func (s *Store) ListExceptions(appID string) []ManualException {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := s.exceptions[appID]
	out := make([]ManualException, len(src))
	copy(out, src)
	return out
}

// ReplaceException swaps one exception record (used by re-verification).
func (s *Store) ReplaceException(appID string, exc ManualException) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.exceptions[appID]
	for i := range list {
		if list[i].ID == exc.ID {
			list[i] = exc
			s.exceptions[appID] = list
			return nil
		}
	}
	return ErrNotFound
}

// AddRun stores a new screening run.
func (s *Store) AddRun(run *ScreeningRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[run.ID] = run
}

// GetRun returns a copy of one run.
func (s *Store) GetRun(id string) (ScreeningRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run, ok := s.runs[id]
	if !ok {
		return ScreeningRun{}, ErrNotFound
	}
	return *run, nil
}

// ListRuns returns an application's runs, newest first.
func (s *Store) ListRuns(appID string) []ScreeningRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []ScreeningRun
	for _, run := range s.runs {
		if run.ApplicationID == appID {
			out = append(out, *run)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// MarkSuperseded marks every other run of the same action as read-only.
func (s *Store) MarkSuperseded(appID, action, keepRunID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, run := range s.runs {
		if run.ApplicationID == appID && run.Action == action &&
			run.ID != keepRunID && run.Status == RunDraft {
			run.Status = RunSupersededReadOnly
		}
	}
}

// ConfirmRun flips a draft run to confirmed under optimistic concurrency.
func (s *Store) ConfirmRun(id string) (ScreeningRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[id]
	if !ok {
		return ScreeningRun{}, ErrNotFound
	}
	if run.Status == RunConfirmed {
		return *run, nil
	}
	if run.Status != RunDraft {
		return ScreeningRun{}, ErrImmutable
	}
	now := time.Now().UTC()
	run.Status = RunConfirmed
	run.ConfirmedAt = &now
	return *run, nil
}

func cloneApplication(app *Application) Application {
	cp := *app
	cp.Fields.Materials = map[string]Material{}
	for k, v := range app.Fields.Materials {
		cp.Fields.Materials[k] = v
	}
	cp.FieldVersion = map[string]int{}
	for k, v := range app.FieldVersion {
		cp.FieldVersion[k] = v
	}
	return cp
}
