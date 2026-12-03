package main

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ContentType enumerates the kinds of content accepted into isolation.
type ContentType string

const (
	ContentHTML     ContentType = "html"
	ContentSVG      ContentType = "svg"
	ContentMarkdown ContentType = "markdown"
)

// SanitizeState is the independent sanitization state of one isolation task.
type SanitizeState string

const (
	SanitizePending SanitizeState = "pending"
	SanitizeRunning SanitizeState = "running"
	SanitizeDone    SanitizeState = "sanitized"
	SanitizeFailed  SanitizeState = "failed"
)

// Decision is the independent human decision of one isolation task.
type Decision string

const (
	DecisionPending  Decision = "pending"
	DecisionApproved Decision = "approved"
	DecisionRejected Decision = "rejected"
)

// ErrQueueClosed is returned when submitting to a closed queue.
var ErrQueueClosed = errors.New("isolation queue is closed")

// ErrGone is returned when content was rejected and purged.
var ErrGone = errors.New("content rejected and purged; it cannot be reopened")

// Task is one isolation task with its own sanitize state and human decision.
type Task struct {
	ID          string        `json:"id"`
	Owner       string        `json:"owner"`
	Type        ContentType   `json:"type"`
	Raw         string        `json:"-"`
	Preview     string        `json:"-"`
	Sanitize    SanitizeState `json:"sanitize"`
	SanitizeErr string        `json:"sanitize_error,omitempty"`
	Decision    Decision      `json:"decision"`
	DecidedBy   string        `json:"decided_by,omitempty"`
	Retained    bool          `json:"retained"`
	Replaces    string        `json:"replaces,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// Public returns the API view of a task. Raw and preview bytes are never
// exposed through the generic view; content only leaves via preview/open.
func (t *Task) Public() Task { return *t }

// Store holds tasks and the per-session preview cache.
type Store struct {
	mu     sync.Mutex
	seq    int
	tasks  map[string]*Task
	cache  map[string]map[string]string // session -> taskID -> preview
	flaky  map[string]bool              // content hashes that already failed once
	closed bool
}

func NewStore() *Store {
	return &Store{
		tasks: make(map[string]*Task),
		cache: make(map[string]map[string]string),
		flaky: make(map[string]bool),
	}
}

func (s *Store) nextID() string {
	s.seq++
	return fmt.Sprintf("iso-%04d", s.seq)
}

// Add enqueues a new isolation task. Rejects submissions after queue close.
func (s *Store) Add(owner string, ctype ContentType, raw, replaces string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrQueueClosed
	}
	now := time.Now()
	t := &Task{
		ID:        s.nextID(),
		Owner:     owner,
		Type:      ctype,
		Raw:       raw,
		Sanitize:  SanitizePending,
		Decision:  DecisionPending,
		Replaces:  replaces,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.tasks[t.ID] = t
	return t, nil
}

func (s *Store) Get(id string) (*Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	return t, ok
}

func (s *Store) List() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, t.Public())
	}
	return out
}
