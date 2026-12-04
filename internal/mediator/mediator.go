package mediator

import (
	"fmt"
	"sync"
	"time"
)

// Clock lets tests control expiry deterministically.
type Clock func() time.Time

// DefaultTokenTTL is the lifetime assigned to a newly issued token.
const DefaultTokenTTL = 60 * time.Second

// Broker is the in-memory permission mediator for embedded components.
type Broker struct {
	mu sync.RWMutex

	clock Clock
	ttl   time.Duration

	seq       int64
	sandboxes map[string]*Sandbox
	tokens    map[string]*Token
	requests  map[string]*PermissionRequest
	resources map[string]*TempResource

	history []*PermissionRequest
}

// New builds a Broker using the real wall clock and default TTL.
func New() *Broker {
	return NewWithClock(time.Now, DefaultTokenTTL)
}

// NewWithClock builds a Broker with an injected clock and token TTL.
func NewWithClock(clock Clock, ttl time.Duration) *Broker {
	if clock == nil {
		clock = time.Now
	}
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	return &Broker{
		clock:     clock,
		ttl:       ttl,
		sandboxes: map[string]*Sandbox{},
		tokens:    map[string]*Token{},
		requests:  map[string]*PermissionRequest{},
		resources: map[string]*TempResource{},
	}
}

func (b *Broker) nextID(prefix string) string {
	b.seq++
	return fmt.Sprintf("%s_%d", prefix, b.seq)
}

func (b *Broker) now() time.Time {
	return b.clock().UTC()
}

// Snapshot returns a point-in-time copy of the request history.
func (b *Broker) History() []*PermissionRequest {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]*PermissionRequest, len(b.history))
	copy(out, b.history)
	return out
}

// FindRequest returns a request by ID.
func (b *Broker) FindRequest(id string) (*PermissionRequest, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	req, ok := b.requests[id]
	if !ok {
		return nil, ErrRequestNotFound
	}
	return req, nil
}
