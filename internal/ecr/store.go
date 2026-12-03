package ecr

import (
	"errors"
	"sort"
	"sync"
	"time"
)

// VersionConflictError means the client submitted a stale baseVersion.
type VersionConflictError struct {
	StoredVersion int
}

func (e *VersionConflictError) Error() string {
	return "version conflict: record has been modified by another request"
}

// Record is a persisted engineering change request.
type Record struct {
	ID             string            `json:"id"`
	ChangeType     string            `json:"changeType"`
	Version        int               `json:"version"`
	ObjectKey      string            `json:"objectKey"`
	Fields         map[string]string `json:"fields"`
	Steps          map[string]string `json:"steps"`
	HistoryNotes   []HistoryNote     `json:"historyNotes"`
	IdempotencyKey string            `json:"idempotencyKey,omitempty"`
	CreatedAt      time.Time         `json:"createdAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
}

// HistoryNote captures a remark that must survive failed submissions.
type HistoryNote struct {
	At      time.Time `json:"at"`
	Author  string    `json:"author"`
	Content string    `json:"content"`
}

// Store is an in-memory, concurrency-safe record store.
type Store struct {
	mu      sync.RWMutex
	records map[string]*Record
}

// NewStore creates an empty store.
func NewStore() *Store {
	return &Store{records: make(map[string]*Record)}
}

// Create persists a new record. An idempotency key already seen returns the
// stored record instead of creating a duplicate, which makes retries safe.
func (s *Store) Create(rec *Record) (*Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if rec.IdempotencyKey != "" {
		if existing := s.findByIdempotencyLocked(rec.IdempotencyKey); existing != nil {
			return cloneRecord(existing), true
		}
	}
	now := time.Now().UTC()
	rec.Version = 1
	rec.CreatedAt = now
	rec.UpdatedAt = now
	s.records[rec.ID] = rec
	return cloneRecord(rec), false
}

// Update applies changes only when baseVersion matches the stored version.
func (s *Store) Update(id string, baseVersion int, fields map[string]string,
	steps map[string]string, notes []HistoryNote) (*Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.records[id]
	if !ok {
		return nil, ErrNotFound
	}
	if baseVersion != rec.Version {
		return nil, &VersionConflictError{StoredVersion: rec.Version}
	}
	rec.Fields = fields
	rec.Steps = steps
	rec.HistoryNotes = notes
	rec.Version++
	rec.UpdatedAt = time.Now().UTC()
	return cloneRecord(rec), nil
}

// Get returns a record by id.
func (s *Store) Get(id string) (*Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.records[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneRecord(rec), nil
}

// List returns all records, newest first.
func (s *Store) List() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Record, 0, len(s.records))
	for _, rec := range s.records {
		out = append(out, *cloneRecord(rec))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

func (s *Store) findByIdempotencyLocked(key string) *Record {
	for _, rec := range s.records {
		if rec.IdempotencyKey == key {
			return rec
		}
	}
	return nil
}

func cloneRecord(rec *Record) *Record {
	clone := *rec
	clone.Fields = make(map[string]string, len(rec.Fields))
	for key, value := range rec.Fields {
		clone.Fields[key] = value
	}
	clone.Steps = make(map[string]string, len(rec.Steps))
	for key, value := range rec.Steps {
		clone.Steps[key] = value
	}
	clone.HistoryNotes = append([]HistoryNote(nil), rec.HistoryNotes...)
	return &clone
}

// ErrNotFound is returned when a record id is unknown.
var ErrNotFound = errors.New("record not found")
