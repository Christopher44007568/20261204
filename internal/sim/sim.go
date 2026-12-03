// Package sim implements a deterministic local API simulator.
// It can switch between healthy and failing modes, and journals every
// response so the exact same result can be replayed later by sequence id.
package sim

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sync"
)

// Mode is the simulator health mode.
type Mode string

const (
	ModeHealthy Mode = "healthy"
	ModeFailing Mode = "failing"
)

// Request describes one simulated data call.
type Request struct {
	Object     string `json:"object"`
	Conditions string `json:"conditions"`
}

// Response is the deterministic result for a Request.
type Response struct {
	Seq        int    `json:"seq"`
	Object     string `json:"object"`
	Conditions string `json:"conditions"`
	Value      int64  `json:"value"`
	Version    string `json:"version"`
}

// journalEntry stores the exact body returned for a sequence id.
type journalEntry struct {
	Status int
	Body   []byte
}

// Simulator serves deterministic responses and supports replay.
type Simulator struct {
	mu      sync.Mutex
	mode    Mode
	seed    int64
	version string
	seq     int
	journal map[int]journalEntry
}

func New(seed int64, version string) *Simulator {
	return &Simulator{
		mode:    ModeHealthy,
		seed:    seed,
		version: version,
		journal: make(map[int]journalEntry),
	}
}

func (s *Simulator) SetMode(m Mode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = m
}

func (s *Simulator) Mode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

// derive computes a stable value from seed+request, so identical inputs
// always produce identical outputs (replayable results).
func (s *Simulator) derive(req Request) int64 {
	h := sha256.New()
	fmt.Fprintf(h, "%d|%s|%s", s.seed, req.Object, req.Conditions)
	sum := h.Sum(nil)
	return int64(binary.BigEndian.Uint64(sum[:8]) % 100000)
}

// Query handles one data request. It records the exact response in the
// journal and returns (status, body).
func (s *Simulator) Query(req Request) (int, []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	seq := s.seq

	var status int
	var body []byte
	if s.mode == ModeFailing {
		status = 500
		body, _ = json.Marshal(map[string]any{
			"error":   "simulated failure",
			"seq":     seq,
			"version": s.version,
		})
	} else {
		status = 200
		body, _ = json.Marshal(Response{
			Seq:        seq,
			Object:     req.Object,
			Conditions: req.Conditions,
			Value:      s.derive(req),
			Version:    s.version,
		})
	}
	s.journal[seq] = journalEntry{Status: status, Body: body}
	return status, body
}

// Replay returns the exact recorded response for a sequence id,
// regardless of the current mode. ok is false for unknown seq.
func (s *Simulator) Replay(seq int) (status int, body []byte, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.journal[seq]
	if !ok {
		return 0, nil, false
	}
	return e.Status, e.Body, true
}
