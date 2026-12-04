// Package engine plans and applies content-pack link rewrites. All output
// lives in an in-memory overlay: nothing is written back to the pack and
// no new files are generated unless the caller explicitly exports.
package engine

import (
	"linkrewriter/internal/mapping"
	"linkrewriter/internal/netstub"
	"linkrewriter/internal/pack"
)

// Rewrite is one applied link change with full provenance.
type Rewrite struct {
	Page          string `json:"page"`
	Offset        int    `json:"offset"`
	Old           string `json:"old"`
	New           string `json:"new"`
	MappingID     string `json:"mapping_id"`
	MappingSource string `json:"mapping_source"` // diff provenance
}

// UnmappedLink is a link with no mapping. It is collected into the
// manifest, never deleted and never auto-resolved.
type UnmappedLink struct {
	Page   string `json:"page"`
	Raw    string `json:"raw"`
	Offset int    `json:"offset"`
	Reason string `json:"reason"`
}

// Unprocessed marks a location the engine could not handle this run.
type Unprocessed struct {
	Page   string `json:"page"`
	Detail string `json:"detail"`
}

// Report is the result of one engine pass.
type Report struct {
	Rewrites    []Rewrite          `json:"rewrites"`
	Unmapped    []UnmappedLink     `json:"unmapped"`
	Conflicts   []mapping.Conflict `json:"conflicts"`
	Unprocessed []Unprocessed      `json:"unprocessed"`
	Incremental bool               `json:"incremental"`
}

// Engine rewrites links for one pack against one mapping store.
type Engine struct {
	pack    *pack.Pack
	store   *mapping.Store
	fetcher netstub.Fetcher
	journal *Journal

	overlay map[string][]byte      // page path -> rewritten content
	links   map[string][]pack.Link // page path -> extracted links
	// depIndex maps a normalized old path to the links that depend on it,
	// so a single mapping edit only recomputes the affected links.
	depIndex map[string][]pack.Link
	// editHistory stacks previous targets per mapping ID for cancel.
	editHistory map[string][]mapping.Entry
	// snapshots allow restoring the pre-run overlay.
	snapshots []snapshot
}

type snapshot struct {
	label   string
	overlay map[string][]byte
}

// New builds an engine. fetcher may be nil; it is only used by preview.
func New(p *pack.Pack, store *mapping.Store, fetcher netstub.Fetcher, j *Journal) *Engine {
	if fetcher == nil {
		fetcher = netstub.NewOffline()
	}
	if j == nil {
		j = NewJournal()
	}
	return &Engine{
		pack:        p,
		store:       store,
		fetcher:     fetcher,
		journal:     j,
		overlay:     make(map[string][]byte),
		links:       make(map[string][]pack.Link),
		depIndex:    make(map[string][]pack.Link),
		editHistory: make(map[string][]mapping.Entry),
	}
}

// Journal exposes the run journal.
func (e *Engine) Journal() *Journal { return e.journal }

// Snapshot records the current overlay so Restore can return to it.
func (e *Engine) Snapshot(label string) {
	cp := make(map[string][]byte, len(e.overlay))
	for k, v := range e.overlay {
		cp[k] = append([]byte(nil), v...)
	}
	e.snapshots = append(e.snapshots, snapshot{label: label, overlay: cp})
}
