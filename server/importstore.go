package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// ImportRequest tracks one in-flight theme import so it can be
// cancelled independently of other requests.
type ImportRequest struct {
	ID        string
	Status    string // "pending", "committed", "cancelled", "expired"
	Variables []ImportVariable
	CreatedAt time.Time
	cancel    context.CancelFunc
}

// ImportVariable is one agreed field set exchanged with the client.
type ImportVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Kind  string `json:"kind"` // "color", "spacing", "radius", "other"
}

// ImportStore keeps pending imports and their cancel functions.
type ImportStore struct {
	mu       sync.Mutex
	requests map[string]*ImportRequest
	ttl      time.Duration
}

func NewImportStore() *ImportStore {
	return &ImportStore{
		requests: make(map[string]*ImportRequest),
		ttl:      10 * time.Minute,
	}
}

var ErrNotFound = errors.New("import request not found")

func newRequestID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "imp_" + hex.EncodeToString(buf), nil
}

// Begin registers a new import request with its own cancellable context.
func (s *ImportStore) Begin(parent context.Context, vars []ImportVariable) (*ImportRequest, context.Context, error) {
	id, err := newRequestID()
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	req := &ImportRequest{
		ID:        id,
		Status:    "pending",
		Variables: vars,
		CreatedAt: time.Now(),
		cancel:    cancel,
	}
	s.mu.Lock()
	s.requests[id] = req
	s.mu.Unlock()
	return req, ctx, nil
}

// Cancel cancels exactly one import request; others keep running.
func (s *ImportStore) Cancel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	req, ok := s.requests[id]
	if !ok {
		return ErrNotFound
	}
	if req.Status == "pending" {
		req.Status = "cancelled"
		req.cancel()
	}
	return nil
}

// Commit marks a pending request as committed.
func (s *ImportStore) Commit(id string) (*ImportRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req, ok := s.requests[id]
	if !ok {
		return nil, ErrNotFound
	}
	if req.Status != "pending" {
		return nil, errors.New("import request is " + req.Status)
	}
	req.Status = "committed"
	return req, nil
}

// Status returns the current status of a request.
func (s *ImportStore) Status(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req, ok := s.requests[id]
	if !ok {
		return "", ErrNotFound
	}
	return req.Status, nil
}

// Sweep removes expired requests and cancels their contexts.
func (s *ImportStore) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-s.ttl)
	for id, req := range s.requests {
		if req.CreatedAt.Before(cutoff) {
			if req.Status == "pending" {
				req.Status = "expired"
				req.cancel()
			}
			delete(s.requests, id)
		}
	}
}
