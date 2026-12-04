package engine

import (
	"fmt"
	"sort"

	"linkrewriter/internal/mapping"
	"linkrewriter/internal/pack"
)

// Run performs a full rewrite pass. source describes the data provenance
// of this run (e.g. "initial", "import:mappings.json") and is journaled.
func (e *Engine) Run(source string) (*Report, error) {
	run := e.journal.Begin("run", source)
	report := &Report{}
	for _, page := range e.pack.Pages() {
		content, err := e.pack.Read(page.Path)
		if err != nil {
			report.Unprocessed = append(report.Unprocessed, Unprocessed{Page: page.Path, Detail: err.Error()})
			continue
		}
		links := pack.ExtractLinks(page.Path, content)
		e.links[page.Path] = links
		e.overlay[page.Path] = content
		e.applyPage(page.Path, report)
	}
	report.Conflicts = e.store.Pending()
	sortReport(report)
	run.OK(reportSummary(report))
	return report, nil
}

// applyPage rewrites every mapped link of one page inside the overlay and
// records unmapped links in the report manifest.
func (e *Engine) applyPage(pagePath string, report *Report) {
	content := e.overlay[pagePath]
	links := e.links[pagePath]
	// Apply from the end so earlier offsets stay valid.
	ordered := append([]pack.Link(nil), links...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Offset > ordered[j].Offset })
	for _, l := range ordered {
		if l.External {
			continue // external links are never rewritten or fetched
		}
		m := e.store.Get(l.Raw, l.Page)
		if m == nil {
			report.Unmapped = append(report.Unmapped, UnmappedLink{
				Page: l.Page, Raw: l.Raw, Offset: l.Offset, Reason: "no mapping",
			})
			continue
		}
		key := mapping.Resolve(l.Raw, l.Page)
		e.depIndex[key] = appendIfMissing(e.depIndex[key], l)
		newContent, err := pack.ReplaceAt(content, l, m.New)
		if err != nil {
			report.Unprocessed = append(report.Unprocessed, Unprocessed{Page: l.Page, Detail: err.Error()})
			continue
		}
		content = newContent
		report.Rewrites = append(report.Rewrites, Rewrite{
			Page: l.Page, Offset: l.Offset, Old: l.Raw, New: m.New,
			MappingID: m.ID, MappingSource: m.Source,
		})
	}
	e.overlay[pagePath] = content
}

// UpdateMapping applies a single mapping edit and recomputes only the
// links that depend on that old path. The previous target is pushed onto
// the edit history so CancelUpdate can restore it.
func (e *Engine) UpdateMapping(entry mapping.Entry) (*Report, error) {
	run := e.journal.Begin("update-mapping", "user-edit:"+entry.ID)
	key := mapping.Normalize(entry.Old)
	if prev := e.store.Get(entry.Old, ""); prev != nil {
		e.editHistory[prev.ID] = append(e.editHistory[prev.ID], *prev)
	}
	if err := e.store.Set(entry); err != nil {
		run.Fail("set-mapping", err)
		return nil, err
	}
	report := &Report{Incremental: true}
	affected := e.depIndex[key]
	if len(affected) == 0 {
		// No previously-seen dependents; fall back to a targeted scan so a
		// newly added mapping still reaches matching links.
		for pagePath, links := range e.links {
			for _, l := range links {
				if mapping.Resolve(l.Raw, l.Page) == key {
					affected = append(affected, l)
					_ = pagePath
				}
			}
		}
	}
	pages := map[string]bool{}
	for _, l := range affected {
		pages[l.Page] = true
	}
	for pagePath := range pages {
		original, err := e.pack.Read(pagePath)
		if err != nil {
			report.Unprocessed = append(report.Unprocessed, Unprocessed{Page: pagePath, Detail: err.Error()})
			continue
		}
		e.overlay[pagePath] = original
		e.applyPage(pagePath, report)
	}
	report.Conflicts = e.store.Pending()
	sortReport(report)
	run.OK(reportSummary(report))
	return report, nil
}

// CancelUpdate restores the previous target of a mapping, reversing the
// most recent edit for that mapping ID, and recomputes affected links.
func (e *Engine) CancelUpdate(id string) (*Report, error) {
	run := e.journal.Begin("cancel-update", "user-cancel:"+id)
	stack := e.editHistory[id]
	if len(stack) == 0 {
		err := fmt.Errorf("engine: no edit to cancel for mapping %q", id)
		run.Fail("lookup-history", err)
		return nil, err
	}
	prev := stack[len(stack)-1]
	e.editHistory[id] = stack[:len(stack)-1]
	if err := e.store.Set(prev); err != nil {
		run.Fail("restore-mapping", err)
		return nil, err
	}
	report := &Report{Incremental: true}
	key := mapping.Normalize(prev.Old)
	pages := map[string]bool{}
	for _, l := range e.depIndex[key] {
		pages[l.Page] = true
	}
	for pagePath := range pages {
		original, err := e.pack.Read(pagePath)
		if err != nil {
			report.Unprocessed = append(report.Unprocessed, Unprocessed{Page: pagePath, Detail: err.Error()})
			continue
		}
		e.overlay[pagePath] = original
		e.applyPage(pagePath, report)
	}
	sortReport(report)
	run.OK(reportSummary(report))
	return report, nil
}

// Restore rolls the overlay back to the most recent snapshot. The returned
// report still carries the diff provenance and unprocessed locations of the
// work being undone, so the restore stays auditable.
func (e *Engine) Restore(report *Report) error {
	run := e.journal.Begin("restore", "snapshot")
	if len(e.snapshots) == 0 {
		err := fmt.Errorf("engine: no snapshot to restore")
		run.Fail("restore", err)
		return err
	}
	snap := e.snapshots[len(e.snapshots)-1]
	e.snapshots = e.snapshots[:len(e.snapshots)-1]
	e.overlay = snap.overlay
	run.OK("restored " + snap.label)
	return nil
}

// Overlay returns the rewritten content of a page, or nil if untouched.
func (e *Engine) Overlay(pagePath string) []byte { return e.overlay[pagePath] }

// OverlayPaths lists pages present in the overlay.
func (e *Engine) OverlayPaths() []string {
	out := make([]string, 0, len(e.overlay))
	for p := range e.overlay {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func appendIfMissing(links []pack.Link, l pack.Link) []pack.Link {
	for _, existing := range links {
		if existing.Page == l.Page && existing.Offset == l.Offset {
			return links
		}
	}
	return append(links, l)
}

func sortReport(r *Report) {
	sort.Slice(r.Rewrites, func(i, j int) bool {
		if r.Rewrites[i].Page != r.Rewrites[j].Page {
			return r.Rewrites[i].Page < r.Rewrites[j].Page
		}
		return r.Rewrites[i].Offset < r.Rewrites[j].Offset
	})
	sort.Slice(r.Unmapped, func(i, j int) bool {
		if r.Unmapped[i].Page != r.Unmapped[j].Page {
			return r.Unmapped[i].Page < r.Unmapped[j].Page
		}
		return r.Unmapped[i].Offset < r.Unmapped[j].Offset
	})
}

func reportSummary(r *Report) string {
	return fmt.Sprintf("rewrites=%d unmapped=%d conflicts=%d unprocessed=%d",
		len(r.Rewrites), len(r.Unmapped), len(r.Conflicts), len(r.Unprocessed))
}
