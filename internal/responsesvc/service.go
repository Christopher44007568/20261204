// Package responsesvc is the local "response service" used for repeatable
// offline-reader tests. It injects deterministic failure responses for mapped
// resources and produces scripted late reading verdicts, plus an audit ring.
package responsesvc

import (
	"sync"
	"time"
)

// Event is one audited service/gateway occurrence.
type Event struct {
	Seq    int64  `json:"seq"`
	Time   string `json:"time"`
	Kind   string `json:"kind"` // fault-fire | mapping-deny | control | late-verdict | late-dropped
	Target string `json:"target,omitempty"`
	Status int    `json:"status,omitempty"`
	Reason string `json:"reason,omitempty"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Rule is one configured failure/verdict script step.
// Target forms: "page:<id>", "logical:<path>", "asset:<path>",
// "late:<pageId>", or "*". Times == 0 means the rule stays active forever.
type Rule struct {
	ID      string `json:"id,omitempty"`
	Target  string `json:"target"`
	Status  int    `json:"status"`
	Reason  string `json:"reason"`
	Times   int    `json:"times"`
	DelayMS int    `json:"delayMs"`
}

type ruleState struct {
	Rule
	Remaining int `json:"remaining"`
}

// Fault is the fired failure description handed to the HTTP layer.
type Fault struct {
	Code    string
	Status  int
	Reason  string
	Target  string
	DelayMS int
}

// Verdict is the late reading-result returned by the response service.
type Verdict struct {
	Source      string `json:"source"`
	PageID      string `json:"pageId"`
	Status      string `json:"status"` // available | unavailable
	Reason      string `json:"reason"`
	Injected    bool   `json:"injected"`
	HTTPStatus  int    `json:"httpStatus,omitempty"`
	DelayMS     int    `json:"delayMs"`
	LatencyMS   int64  `json:"latencyMs"`
	CheckedAt   string `json:"checkedAt"`
	ServiceNote string `json:"serviceNote,omitempty"`
}

// Service is the concurrency-safe response service.
type Service struct {
	mu                 sync.Mutex
	rules              []*ruleState
	lastScript         []Rule
	audit              []Event
	seq                int64
	DefaultLateDelayMS int
}

// New creates a service with healthy defaults.
func New() *Service {
	return &Service{DefaultLateDelayMS: 450}
}

// SetLateDelay configures the normal (healthy) late-result latency.
func (s *Service) SetLateDelay(ms int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ms < 0 {
		ms = 0
	}
	s.DefaultLateDelayMS = ms
}

// LateDelay returns the configured healthy delay.
func (s *Service) LateDelay() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.DefaultLateDelayMS
}

// Arm replaces the active rules and remembers the script for replay.
func (s *Service) Arm(rules []Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastScript = append([]Rule(nil), rules...)
	s.rules = make([]*ruleState, 0, len(rules))
	for i, r := range rules {
		if r.Status == 0 {
			r.Status = 503
		}
		if r.Times < 0 {
			r.Times = 0
		}
		remaining := r.Times
		if r.Times == 0 {
			remaining = -1 // infinite
		}
		rr := r
		if rr.ID == "" {
			rr.ID = "rule-" + itoa(i+1)
		}
		s.rules = append(s.rules, &ruleState{Rule: rr, Remaining: remaining})
	}
	s.logLocked(Event{Kind: "control", Detail: "armed " + itoa(len(rules)) + " rule(s)"})
}

// Replay re-arms the last script from step zero.
func (s *Service) Replay() int {
	s.mu.Lock()
	script := append([]Rule(nil), s.lastScript...)
	s.mu.Unlock()
	if len(script) == 0 {
		return 0
	}
	s.Arm(script)
	return len(script)
}

// Reset clears all rules and the remembered script.
func (s *Service) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules = nil
	s.lastScript = nil
	s.logLocked(Event{Kind: "control", Detail: "fault script reset"})
}

// AddRule appends one rule to the active script (and the replay snapshot).
func (s *Service) AddRule(r Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Status == 0 {
		r.Status = 503
	}
	remaining := r.Times
	if r.Times == 0 {
		remaining = -1
	}
	if r.ID == "" {
		r.ID = "rule-" + itoa(len(s.rules)+1)
	}
	s.rules = append(s.rules, &ruleState{Rule: r, Remaining: remaining})
	s.lastScript = append(s.lastScript, r)
	s.logLocked(Event{Kind: "control", Detail: "added rule " + r.Target + " -> " + itoa(r.Status)})
}

// Config describes the current service configuration for the UI/API.
type Config struct {
	Rules              []RuleView `json:"rules"`
	ScriptSteps        int        `json:"scriptSteps"`
	DefaultLateDelayMS int        `json:"defaultLateDelayMs"`
	AuditEvents        int        `json:"auditEvents"`
}

// RuleView is a rule with its remaining fire count.
type RuleView struct {
	Rule
	Remaining int `json:"remaining"` // -1 means infinite
}

// Config returns a snapshot of the configuration.
func (s *Service) Config() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := Config{DefaultLateDelayMS: s.DefaultLateDelayMS, ScriptSteps: len(s.lastScript), AuditEvents: len(s.audit)}
	for _, r := range s.rules {
		cfg.Rules = append(cfg.Rules, RuleView{Rule: r.Rule, Remaining: r.Remaining})
	}
	return cfg
}

// Fire evaluates rules against a target key such as "page:home". The first
// matching active rule consumes one occurrence and is returned.
func (s *Service) Fire(target, path string) *Fault {
	return s.FireAny([]string{target}, path)
}

// FireAny evaluates rules against several candidate target keys (for example
// "page:home" and "logical:pages/home.html"); the first matching rule wins.
func (s *Service) FireAny(targets []string, path string) *Fault {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rules {
		if r.Remaining == 0 {
			continue
		}
		matched := false
		for _, t := range targets {
			if r.matches(t) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if r.Remaining > 0 {
			r.Remaining--
		}
		status := r.Status
		if status < 400 {
			status = 503
		}
		reason := r.Reason
		if reason == "" {
			reason = "响应服务注入失败：" + targets[0] + " 返回 " + itoa(status)
		}
		s.logLocked(Event{Kind: "fault-fire", Target: r.Target, Status: status, Reason: reason, Path: path})
		return &Fault{Code: "injected_failure", Status: status, Reason: reason, Target: r.Target, DelayMS: r.DelayMS}
	}
	return nil
}

func (r *ruleState) matches(target string) bool {
	if r.Target == "*" || r.Target == target {
		return true
	}
	// Allow "page:home" rule to also match the logical page route when the
	// caller reports the logical target separately? Keep exact semantics;
	// callers emit the canonical target keys.
	return false
}

// LateVerdict produces the (possibly scripted) delayed reading result.
func (s *Service) LateVerdict(pageID string) Verdict {
	start := time.Now()
	target := "late:" + pageID
	f := s.Fire(target, "/__api/reading/late?page="+pageID)
	delay := s.LateDelay()
	if f != nil {
		delay = f.DelayMS
		if delay <= 0 {
			delay = 0
		}
		time.Sleep(time.Duration(delay) * time.Millisecond)
		v := Verdict{
			Source: "response-service", PageID: pageID, Status: "unavailable",
			Reason: f.Reason, Injected: true, HTTPStatus: f.Status, DelayMS: delay,
			LatencyMS: time.Since(start).Milliseconds(), CheckedAt: nowRFC(),
			ServiceNote: "Go 响应服务按故障脚本返回失败结论（迟到结果）",
		}
		s.record(Event{Kind: "late-verdict", Target: target, Status: f.Status, Reason: f.Reason,
			Detail: "injected late verdict"})
		return v
	}
	time.Sleep(time.Duration(delay) * time.Millisecond)
	v := Verdict{
		Source: "response-service", PageID: pageID, Status: "available",
		Reason:   "响应服务复核通过：映射资源可访问，内容指纹与清单一致（健康结果）",
		Injected: false, DelayMS: delay, LatencyMS: time.Since(start).Milliseconds(),
		CheckedAt: nowRFC(), ServiceNote: "默认健康迟到结果",
	}
	s.record(Event{Kind: "late-verdict", Target: target, Status: 200, Reason: v.Reason})
	return v
}

// RecordDeny records a gateway mapping/boundary denial.
func (s *Service) RecordDeny(target, path, reason string) {
	s.record(Event{Kind: "mapping-deny", Target: target, Path: path, Reason: reason})
}

// RecordControl records a host/control event (e.g. stale late dropped).
func (s *Service) RecordControl(kind, target, detail string) {
	s.record(Event{Kind: kind, Target: target, Detail: detail})
}

// Audit returns the ring of events, oldest first.
func (s *Service) Audit() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Event, len(s.audit))
	copy(out, s.audit)
	return out
}

func (s *Service) record(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logLocked(e)
}

func (s *Service) logLocked(e Event) {
	s.seq++
	e.Seq = s.seq
	if e.Time == "" {
		e.Time = nowRFC()
	}
	s.audit = append(s.audit, e)
	if len(s.audit) > 400 {
		s.audit = s.audit[len(s.audit)-400:]
	}
}

const rfc3339MilliLayout = "2006-01-02T15:04:05.000Z07:00"

func nowRFC() string { return time.Now().UTC().Format(rfc3339MilliLayout) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
