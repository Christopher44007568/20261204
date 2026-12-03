package loan

import (
	"sync"
	"time"
)

// Repository stores applications. Commit applies a mutation only when the
// expected base version still matches; the new application snapshot is
// written in one step so exhibits can never diverge across versions.
type Repository interface {
	Get(id string) (*Application, error)
	Commit(id string, expectedVersion int, mutate func(*Application) error, now time.Time) (*Application, error)
	Create(app *Application) error
}

type memoryRepository struct {
	mu   sync.Mutex
	apps map[string]*Application
}

// NewMemoryRepository builds the default in-memory repository.
func NewMemoryRepository() Repository {
	return &memoryRepository{apps: map[string]*Application{}}
}

func (r *memoryRepository) Get(id string) (*Application, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	app, ok := r.apps[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneApplication(app), nil
}

func (r *memoryRepository) Create(app *Application) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.apps[app.ID]; ok {
		return ErrConflict
	}
	r.apps[app.ID] = cloneApplication(app)
	return nil
}

func (r *memoryRepository) Commit(id string, expectedVersion int, mutate func(*Application) error, now time.Time) (*Application, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	current, ok := r.apps[id]
	if !ok {
		return nil, ErrNotFound
	}
	if current.Version != expectedVersion {
		// Fast target switching: a request built against an older version
		// is rejected; the service never restores stale state over newer edits.
		return nil, ErrConflict
	}

	// Mutate a private working copy. If mutate fails, stored state is
	// untouched, so no partial multi-exhibit commit is possible.
	working := cloneApplication(current)
	if err := mutate(working); err != nil {
		return nil, err
	}
	working.Version = current.Version + 1
	working.UpdatedAt = now.UTC()
	r.apps[id] = working
	return cloneApplication(working), nil
}

func cloneExhibits(in []Exhibit) []Exhibit {
	out := make([]Exhibit, len(in))
	for i, exhibit := range in {
		out[i] = exhibit
		if exhibit.Transports != nil {
			out[i].Transports = append([]TransportMode(nil), exhibit.Transports...)
		}
	}
	return out
}

func cloneMaterials(in []Material) []Material {
	out := make([]Material, len(in))
	for i, mat := range in {
		out[i] = Material{
			Code: mat.Code, Title: mat.Title, RequiredBy: cloneSources(mat.RequiredBy),
		}
	}
	return out
}

func cloneCountersigns(in []Countersign) []Countersign {
	out := make([]Countersign, len(in))
	for i, sign := range in {
		out[i] = Countersign{
			Code: sign.Code, Title: sign.Title, Approver: sign.Approver,
			RequiredBy: cloneSources(sign.RequiredBy),
		}
	}
	return out
}

func cloneApplication(app *Application) *Application {
	return &Application{
		ID: app.ID, Version: app.Version, Status: app.Status,
		Exhibits:     cloneExhibits(app.Exhibits),
		Materials:    cloneMaterials(app.Materials),
		Countersigns: cloneCountersigns(app.Countersigns),
		UpdatedAt:    app.UpdatedAt,
	}
}
