// Package session manages the interactive repair workflow. Every repair
// round owns exclusive, ephemeral state (working copy, preview, selection).
// That state is destroyed when the round is confirmed, cancelled, or
// replaced, so stale round data can never leak into the next operation.
package session

import (
	"errors"
	"sync"
	"time"

	"emailsafe/internal/scanner"
)

var (
	ErrNoActiveRound   = errors.New("当前没有进行中的修复轮次")
	ErrRoundDestroyed  = errors.New("该轮次的专属状态已销毁")
	ErrIssueNotInRound = errors.New("所选问题不属于当前轮次")
)

// Round is the exclusive state of one repair operation.
type Round struct {
	ID            int
	StartedAt     time.Time
	Destroyed     bool
	StartHTML     []byte
	Working       []byte
	Report        *scanner.Report
	Selected      map[int]bool
	Preview       []byte
	PreviewReport *scanner.Report
	previewFile   string
}

// Remaining returns the issue count of the latest preview, or the current
// report count before a preview exists.
func (r *Round) Remaining() int {
	if r.PreviewReport != nil {
		return r.PreviewReport.Total
	}
	return r.Report.Total
}

// Session holds the durable template content and at most one active round.
type Session struct {
	mu      sync.Mutex
	current []byte
	rules   []scanner.Rule
	active  *Round
	seq     int
	log     []RoundLog
}

// RoundLog records the outcome and destruction of a round.
type RoundLog struct {
	RoundID   int
	Outcome   string // "confirmed" | "cancelled" | "replaced"
	Fixed     int
	Remaining int
	At        time.Time
}

func New(html []byte, rules []scanner.Rule) *Session {
	return &Session{
		current: append([]byte(nil), html...),
		rules:   rules,
		log:     []RoundLog{},
	}
}

// CurrentHTML returns the durable, confirmed template content.
func (s *Session) CurrentHTML() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.current...)
}

// ActiveRound returns the current round or nil. Ephemeral state is never
// reused across rounds.
func (s *Session) ActiveRound() *Round {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.active.Destroyed {
		return nil
	}
	return s.active
}

// BeginRound starts a fresh repair round. Any pre-existing active round is
// destroyed first and its working copy is discarded.
func (s *Session) BeginRound() (*Round, *scanner.Report) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		s.destroyLocked("replaced")
	}
	s.seq++
	report := scanner.Scan(s.current, s.rules)
	selected := map[int]bool{}
	for _, is := range report.Issues {
		if is.Rules == nil || is.Rules.Effective != scanner.DecisionAllow {
			selected[is.ID] = true
		}
	}
	s.active = &Round{
		ID:        s.seq,
		StartedAt: time.Now(),
		StartHTML: append([]byte(nil), s.current...),
		Working:   append([]byte(nil), s.current...),
		Report:    report,
		Selected:  selected,
	}
	return s.active, report
}
