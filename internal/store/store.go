package store

import (
	"errors"
	"sync"
	"time"

	"pubcheck/internal/checker"
	"pubcheck/internal/domain"
)

var (
	ErrNotFound      = errors.New("record not found")
	ErrConflicting   = errors.New("record version conflict")
	ErrBuildBlocked  = errors.New("release package build blocked")
	ErrConfirmDenied = errors.New("only copyright or sensitive findings can be confirmed")
	ErrExportFailed  = errors.New("export failed")
)

// Exporter writes package bytes to a destination. Implementations must be
// atomic: a failure must not leave a publishable artifact behind.
type Exporter interface {
	Write(path string, payload []byte) error
}

type Store struct {
	mu        sync.RWMutex
	docs      map[string]*domain.Document
	clock     checker.Clock
	engine    *checker.Engine
	exporter  Exporter
	exportDir string
}

func New(clock checker.Clock, exporter Exporter, exportDir string) *Store {
	if clock == nil {
		clock = time.Now
	}
	return &Store{
		docs:      make(map[string]*domain.Document),
		clock:     clock,
		engine:    checker.New(clock),
		exporter:  exporter,
		exportDir: exportDir,
	}
}

func (s *Store) CreateDocument(doc *domain.Document) *domain.Document {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock().UTC()
	for index := range doc.Blocks {
		doc.Blocks[index].Fingerprint = domain.BlockFingerprint(
			doc.Blocks[index].Kind, doc.Blocks[index].Content)
		doc.Blocks[index].UpdatedAt = now
	}
	doc.ReleaseNote.Digest = domain.ReleaseDigest(
		doc.ReleaseNote.Version, doc.ReleaseNote.Date, doc.ReleaseNote.Summary)
	doc.ReleaseNote.UpdatedAt = now
	doc.Fingerprint = domain.DocumentFingerprint(doc.Blocks, doc.ReleaseNote)
	doc.Version = 1
	doc.UpdatedAt = now
	doc.Checks = []domain.Check{}
	doc.Packages = []domain.Package{}
	s.docs[doc.ID] = doc
	return cloneDocument(doc)
}

func (s *Store) GetDocument(docID string) (*domain.Document, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneDocument(doc), nil
}

func (s *Store) ListDocuments() []*domain.Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.Document, 0, len(s.docs))
	for _, doc := range s.docs {
		out = append(out, cloneDocument(doc))
	}
	return out
}
