package embedgroup

import "time"

// RunStatus tracks a single execution round of the embedded-group step.
type RunStatus string

const (
	RunRunning RunStatus = "running"
	RunDone    RunStatus = "done"
)

// ErrorCandidate is an error scenario produced for a run. It preserves the
// originating request identity so retries stay traceable.
type ErrorCandidate struct {
	ID         string    `json:"id"`
	RunID      string    `json:"runId"`
	RequestID  string    `json:"requestId"`
	Capability string    `json:"capability,omitempty"`
	Code       string    `json:"code"`
	Message    string    `json:"message"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Draft is a saved, resumable piece of work. It is tagged with its owner and
// may only be continued by that owner.
type Draft struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"ownerId"`
	Label     string    `json:"label"`
	Payload   string    `json:"payload"`
	Continued bool      `json:"continued"`
	UpdatedAt time.Time `json:"updatedAt"`
	CreatedAt time.Time `json:"createdAt"`
}

// Run is one execution round. Every round gets an independent run identity,
// distinct from every previous or subsequent round.
type Run struct {
	ID         string            `json:"id"`
	Round      int               `json:"round"`
	Status     RunStatus         `json:"status"`
	Version    int               `json:"version"`
	State      map[string]any    `json:"state"`
	Candidates []*ErrorCandidate `json:"candidates"`
	StartedAt  time.Time         `json:"startedAt"`
	FinishedAt time.Time         `json:"finishedAt,omitempty"`
}

// View is the synchronized projection rendered by both host views. Both views
// read the same version, so they stay in sync across a new execution round.
type View struct {
	Version     int      `json:"version"`
	ActiveRunID string   `json:"activeRunId,omitempty"`
	Runs        []*Run   `json:"runs"`
	Drafts      []*Draft `json:"drafts"`
}
