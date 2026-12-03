// Package trace keeps a server-side log of host input events so that,
// after a host failure, the input source and version can still be
// located (it survives a host page reload).
package trace

import (
	"sync"
	"time"
)

// Event records one host input with its source and version context.
type Event struct {
	Seq             int64     `json:"seq"`
	Time            time.Time `json:"time"`
	Kind            string    `json:"kind"` // load|input|terminate|crash|timeout|unload
	PluginID        string    `json:"pluginId"`
	ManifestVersion string    `json:"manifestVersion"`
	InstanceID      string    `json:"instanceId"`
	Object          string    `json:"object,omitempty"`
	Conditions      string    `json:"conditions,omitempty"`
	Detail          string    `json:"detail,omitempty"`
}

// Store is a bounded in-memory ring of events.
type Store struct {
	mu     sync.Mutex
	next   int64
	cap    int
	events []Event
}

func NewStore(capacity int) *Store {
	if capacity <= 0 {
		capacity = 1024
	}
	return &Store{cap: capacity}
}

// Append records an event and returns its assigned sequence.
func (s *Store) Append(e Event) Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	e.Seq = s.next
	e.Time = time.Now().UTC()
	if len(s.events) == s.cap {
		copy(s.events, s.events[1:])
		s.events = s.events[:s.cap-1]
	}
	s.events = append(s.events, e)
	return e
}

// List returns the most recent events, newest last. limit<=0 means all.
func (s *Store) List(limit int) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	evs := s.events
	if limit > 0 && len(evs) > limit {
		evs = evs[len(evs)-limit:]
	}
	out := make([]Event, len(evs))
	copy(out, evs)
	return out
}

// LastFor returns the most recent event for an instance, or false.
func (s *Store) LastFor(instanceID string) (Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.events) - 1; i >= 0; i-- {
		if s.events[i].InstanceID == instanceID {
			return s.events[i], true
		}
	}
	return Event{}, false
}
