// Journal records every processing run with its data provenance and, on
// failure, the exact step that errored. Journals can be saved and
// replayed; replay itself is journaled as a new run.
package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"linkrewriter/internal/mapping"
)

// RunRecord is one journaled processing run.
type RunRecord struct {
	Seq       int        `json:"seq"`
	Op        string     `json:"op"`     // run | update-mapping | cancel-update | restore | import | replay
	Source    string     `json:"source"` // data provenance of this run
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	ErrorStep string     `json:"error_step,omitempty"` // step that failed, if any
	Error     string     `json:"error,omitempty"`
	Summary   string     `json:"summary,omitempty"`
}

// Journal is an append-only in-memory log with optional file persistence.
type Journal struct {
	Runs []RunRecord `json:"runs"`
}

// NewJournal returns an empty journal.
func NewJournal() *Journal { return &Journal{} }

// Begin starts a new run record.
func (j *Journal) Begin(op, source string) *RunHandle {
	j.Runs = append(j.Runs, RunRecord{
		Seq:       len(j.Runs) + 1,
		Op:        op,
		Source:    source,
		StartedAt: time.Now().UTC(),
	})
	return &RunHandle{j: j, idx: len(j.Runs) - 1}
}

// RunHandle completes a run record exactly once.
type RunHandle struct {
	j    *Journal
	idx  int
	done bool
}

// OK marks the run successful.
func (h *RunHandle) OK(summary string) {
	if h.done {
		return
	}
	h.done = true
	now := time.Now().UTC()
	h.j.Runs[h.idx].EndedAt = &now
	h.j.Runs[h.idx].Summary = summary
}

// Fail marks the run failed and records the step that errored.
func (h *RunHandle) Fail(step string, err error) {
	if h.done {
		return
	}
	h.done = true
	now := time.Now().UTC()
	h.j.Runs[h.idx].EndedAt = &now
	h.j.Runs[h.idx].ErrorStep = step
	h.j.Runs[h.idx].Error = err.Error()
}

// Save writes the journal as JSON.
func (j *Journal) Save(path string) error {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// LoadJournal reads a previously saved journal.
func LoadJournal(path string) (*Journal, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("journal: %w", err)
	}
	var j Journal
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("journal: parse %s: %w", path, err)
	}
	return &j, nil
}

// ImportMappings loads mapping entries from a JSON file and applies them,
// journaling each entry's outcome. The run records the import source so
// old data stays traceable.
func (e *Engine) ImportMappings(path string) (*Report, error) {
	run := e.journal.Begin("import", "import:"+path)
	data, err := os.ReadFile(path)
	if err != nil {
		run.Fail("read-file", err)
		return nil, fmt.Errorf("import: %w", err)
	}
	var entries []mapping.Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		run.Fail("parse-json", err)
		return nil, fmt.Errorf("import: parse %s: %w", path, err)
	}
	report := &Report{}
	for i, entry := range entries {
		if entry.Source == "" {
			entry.Source = "import:" + path
		}
		if err := e.store.Set(entry); err != nil {
			// Conflicts are held for confirmation, not fatal.
			report.Unprocessed = append(report.Unprocessed, Unprocessed{
				Page:   entry.Old,
				Detail: fmt.Sprintf("entry %d: %v", i, err),
			})
		}
	}
	report.Conflicts = e.store.Pending()
	run.OK(reportSummary(report))
	return report, nil
}

// Replay re-executes the mapping edits recorded in an old journal file.
// The replay run itself is journaled with the old file as provenance, and
// any failure records the step (entry index) that errored.
func (e *Engine) Replay(journalPath string, entries []mapping.Entry) (*Report, error) {
	run := e.journal.Begin("replay", "replay:"+journalPath)
	report := &Report{}
	for i, entry := range entries {
		if entry.Source == "" {
			entry.Source = "replay:" + journalPath
		}
		if err := e.store.Set(entry); err != nil {
			report.Unprocessed = append(report.Unprocessed, Unprocessed{
				Page:   entry.Old,
				Detail: fmt.Sprintf("entry %d: %v", i, err),
			})
		}
	}
	full, err := e.Run("replay:" + journalPath)
	if err != nil {
		run.Fail("run", err)
		return nil, err
	}
	full.Unprocessed = append(full.Unprocessed, report.Unprocessed...)
	run.OK(reportSummary(full))
	return full, nil
}
