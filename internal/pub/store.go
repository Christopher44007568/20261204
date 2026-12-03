package pub

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ErrNotFound is returned when a case/source does not exist.
var ErrNotFound = errors.New("not found")

// FSBlobStore stores attachment bytes under <root>/blobs.
type FSBlobStore struct {
	root string
}

// NewFSBlobStore creates a filesystem blob store rooted at dir.
func NewFSBlobStore(dir string) *FSBlobStore {
	return &FSBlobStore{root: dir}
}

// Put writes content atomically-ish (mkdir + write) and returns a path
// relative to the data directory for portability.
func (b *FSBlobStore) Put(caseID, slotID string, version int, fileName string, data []byte) (string, error) {
	safeName := sanitizeFileName(fileName)
	dir := filepath.Join(b.root, caseID, slotID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("v%d-%s", version, safeName)
	full := filepath.Join(dir, name)
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, full); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(filepath.Dir(b.root), full)
	if err != nil {
		return full, nil
	}
	return filepath.ToSlash(rel), nil
}

// Delete removes the given blob paths (relative to data dir parent of blobs).
func (b *FSBlobStore) Delete(paths []string) error {
	for _, p := range paths {
		if p == "" {
			continue
		}
		full := p
		if !filepath.IsAbs(p) {
			full = filepath.Join(filepath.Dir(b.root), filepath.FromSlash(p))
		}
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func sanitizeFileName(name string) string {
	name = filepath.Base(name)
	out := make([]rune, 0, len(name))
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			out = append(out, r)
		case r == '.' || r == '-' || r == '_':
			out = append(out, r)
		default:
			out = append(out, '_')
		}
	}
	s := string(out)
	if s == "" || s == "." {
		s = "file.bin"
	}
	return s
}

// RequestRecord is one isolated per-request log capture for the debug/trace
// endpoint and page-comparison tooling.
type RequestRecord struct {
	ID         string   `json:"id"`
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Status     int      `json:"status"`
	DurationMS int64    `json:"duration_ms"`
	Lines      []string `json:"lines"`
	At         string   `json:"at"`
}

// Store is the concurrency-safe persistence layer.
type Store struct {
	mu       sync.Mutex
	dataFile string
	blobs    BlobStore
	catalog  *Catalog
	db       *DB
	requests []RequestRecord
	reqMu    sync.Mutex
}

// NewStore loads (or seeds) the JSON database in dataDir.
func NewStore(dataDir string, cat *Catalog) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dataFile: filepath.Join(dataDir, "pubintake.json"),
		blobs:    NewFSBlobStore(filepath.Join(dataDir, "blobs")),
		catalog:  cat,
		requests: []RequestRecord{},
	}
	raw, err := os.ReadFile(s.dataFile)
	switch {
	case err == nil:
		var db DB
		if err := json.Unmarshal(raw, &db); err != nil {
			return nil, fmt.Errorf("parse %s: %w", s.dataFile, err)
		}
		if db.Cases == nil {
			db.Cases = map[string]*Case{}
		}
		if db.Sources == nil {
			db.Sources = map[string]*SourceObject{}
		}
		s.db = &db
	case os.IsNotExist(err):
		s.db = SeedDB()
		if err := s.persistLocked(); err != nil {
			return nil, err
		}
		if err := WriteSeedBlobs(dataDir, s.db); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	return s, nil
}

// Catalog returns the active catalog.
func (s *Store) Catalog() *Catalog { return s.catalog }

// Blobs exposes the blob store for handlers that need direct writes.
func (s *Store) Blobs() BlobStore { return s.blobs }

func (s *Store) persistLocked() error {
	raw, err := json.MarshalIndent(s.db, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.dataFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.dataFile)
}

// SnapshotDB returns a deep-ish copy for safe reads.
func (s *Store) SnapshotDB() DB {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.db
}

// ListCases returns case summary views ordered by id.
func (s *Store) ListCases() []*View {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.db.Cases))
	for id := range s.db.Cases {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*View, 0, len(ids))
	for _, id := range ids {
		out = append(out, NewView(s.db.Cases[id], s.catalog))
	}
	return out
}

// GetCase returns a view.
func (s *Store) GetCase(id string) (*View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.db.Cases[id]
	if !ok {
		return nil, ErrNotFound
	}
	return NewView(c, s.catalog), nil
}

// ListSources returns sources ordered by id.
func (s *Store) ListSources() []*SourceObject {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.db.Sources))
	for id := range s.db.Sources {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*SourceObject, 0, len(ids))
	for _, id := range ids {
		src := s.db.Sources[id]
		cp := *src
		out = append(out, &cp)
	}
	return out
}

// MutateCase runs fn under the store lock and persists on success.
func (s *Store) MutateCase(id string, fn func(c *Case) error) (*View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.db.Cases[id]
	if !ok {
		return nil, ErrNotFound
	}
	if err := fn(c); err != nil {
		return nil, err
	}
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return NewView(c, s.catalog), nil
}

// CreateCase inserts a new case and persists.
func (s *Store) CreateCase(c *Case) (*View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.db.Cases[c.ID]; exists {
		return nil, apiError(409, "CASE_EXISTS", "受理单已存在: %s", c.ID)
	}
	s.db.Cases[c.ID] = c
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return NewView(c, s.catalog), nil
}

// RecordStale appends a stale-callback trace entry without changing the case
// revision and persists it (丢弃但留痕).
func (s *Store) RecordStale(caseID, requestID, kind, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.db.Cases[caseID]
	if !ok {
		return ErrNotFound
	}
	c.StaleLog = append(c.StaleLog, StaleEntry{
		Seq: c.Seq + 1, At: Stamp(), Kind: kind, RequestID: requestID, Detail: detail,
	})
	if len(c.StaleLog) > 200 {
		c.StaleLog = c.StaleLog[len(c.StaleLog)-200:]
	}
	return s.persistLocked()
}

// DeleteSource marks a source object deleted and mirrors the flag into linked
// cases. The case snapshots and saved results are untouched.
func (s *Store) DeleteSource(sourceID string) (*SourceObject, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.db.Sources[sourceID]
	if !ok {
		return nil, nil, ErrNotFound
	}
	src.Deleted = true
	linked := []string{}
	for _, c := range s.db.Cases {
		if c.SourceID != sourceID {
			continue
		}
		c.SourceDeleted = true
		if c.Source != nil {
			c.Source.Deleted = true
		}
		addEvent(c, "source.deleted",
			fmt.Sprintf("源对象 %s 已被删除；出版物环节继续展示已保存的受理结果", sourceID), "")
		linked = append(linked, c.ID)
	}
	sort.Strings(linked)
	if err := s.persistLocked(); err != nil {
		return nil, nil, err
	}
	cp := *src
	return &cp, linked, nil
}

// AddRequestRecord stores one per-request isolated log capture.
func (s *Store) AddRequestRecord(rec RequestRecord) {
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	s.requests = append(s.requests, rec)
	if len(s.requests) > 200 {
		s.requests = s.requests[len(s.requests)-200:]
	}
}

// RequestRecords returns recent request captures, newest last.
func (s *Store) RequestRecords(limit int) []RequestRecord {
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	out := make([]RequestRecord, len(s.requests))
	copy(out, s.requests)
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// RequestRecord returns one capture by id.
func (s *Store) RequestRecord(id string) (RequestRecord, bool) {
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	for i := len(s.requests) - 1; i >= 0; i-- {
		if s.requests[i].ID == id {
			return s.requests[i], true
		}
	}
	return RequestRecord{}, false
}

// cloneCase returns a detached deep copy so HTTP response encoding can read
// the snapshot after the store lock is released without racing concurrent
// mutations.
func cloneCase(c *Case) *Case {
	raw, err := json.Marshal(c)
	if err != nil {
		// All Case fields are JSON-serializable concrete types.
		panic(fmt.Sprintf("cloneCase marshal: %v", err))
	}
	var cp Case
	if err := json.Unmarshal(raw, &cp); err != nil {
		panic(fmt.Sprintf("cloneCase unmarshal: %v", err))
	}
	return &cp
}
