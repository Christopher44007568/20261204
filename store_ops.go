package main

import "time"

// touch updates the task timestamp. Caller must hold s.mu.
func (s *Store) touch(t *Task) { t.UpdatedAt = time.Now() }

// Snapshot returns a consistent copy of a task under lock, so HTTP
// handlers never read mutable task fields without synchronization.
func (s *Store) Snapshot(id string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return Task{}, false
	}
	return t.Public(), true
}

// Decide records the human decision for one task. A rejection purges the
// raw and sanitized bytes and every cached copy, so the content can never
// be reopened from history or cache through any entry point.
func (s *Store) Decide(id, by string, approve bool) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return Task{}, errNotFound(id)
	}
	if t.Decision != DecisionPending {
		return t.Public(), nil // decisions are final and independent per task
	}
	t.DecidedBy = by
	if approve {
		t.Decision = DecisionApproved
	} else {
		t.Decision = DecisionRejected
		s.purgeLocked(t)
	}
	s.touch(t)
	return t.Public(), nil
}

// purgeLocked destroys content bytes and cached copies of a task.
// Caller must hold s.mu.
func (s *Store) purgeLocked(t *Task) {
	t.Raw = ""
	t.Preview = ""
	for session := range s.cache {
		delete(s.cache[session], t.ID)
	}
}

// CachePreview stores a sanitized preview in the session cache.
func (s *Store) CachePreview(session, taskID, preview string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache[session] == nil {
		s.cache[session] = make(map[string]string)
	}
	s.cache[session][taskID] = preview
}

// CachedPreview returns a cached preview for a session, if any.
func (s *Store) CachedPreview(session, taskID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.cache[session][taskID]
	return p, ok
}

// ClearSession drops every cached preview of a session. It is called after
// each continue-operation in the isolation stage, on success and on failure.
func (s *Store) ClearSession(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, session)
}

// SessionCacheSize reports how many previews a session currently caches.
func (s *Store) SessionCacheSize(session string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.cache[session])
}

// Close closes the queue. Unfinished tasks keep their owner and are marked
// retained instead of being silently dropped.
func (s *Store) Close() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	var retained []Task
	for _, t := range s.tasks {
		unfinished := t.Decision == DecisionPending && t.Sanitize != SanitizeFailed
		if unfinished {
			t.Retained = true
			s.touch(t)
			retained = append(retained, t.Public())
		}
	}
	return retained
}

// Closed reports whether the queue has been closed.
func (s *Store) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// flakyShouldFail reports whether this content must fail once with a
// timeout, simulating a flaky upstream fetch. The first attempt for a
// given content hash fails; later attempts (retries) succeed.
func (s *Store) flakyShouldFail(hash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flaky[hash] {
		return false
	}
	s.flaky[hash] = true
	return true
}

type notFoundError string

func errNotFound(id string) error { return notFoundError(id) }

func (e notFoundError) Error() string { return "task not found: " + string(e) }

// IsNotFound reports whether err is a missing-task error.
func IsNotFound(err error) bool {
	_, ok := err.(notFoundError)
	return ok
}
