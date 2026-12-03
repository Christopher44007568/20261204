package scanner

// ApplyFixes returns a copy of html in which every issue selected by keep
// has been neutralized. The same implementation backs interactive fixes and
// safe previews, so a post-fix rescan matches the previewed remaining count.
// Issues whose effective rule decision is "allow" are left untouched.
func ApplyFixes(html []byte, report *Report, keep func(Issue) bool) []byte {
	fixes := actionable(report, keep)
	out := append([]byte(nil), html...)

	selected := map[int]bool{}
	for _, is := range fixes {
		selected[is.ID] = true
	}

	edits := planEdits(out, fixes, selected)
	return applyEdits(out, edits)
}

func actionable(report *Report, keep func(Issue) bool) []Issue {
	out := []Issue{}
	for _, is := range report.Issues {
		if is.Rules != nil && is.Rules.Effective == DecisionAllow {
			continue
		}
		if keep == nil || keep(is) {
			out = append(out, is)
		}
	}
	return out
}

func replace(html []byte, start, end int, with []byte) []byte {
	out := make([]byte, 0, len(html)-(end-start)+len(with))
	out = append(out, html[:start]...)
	out = append(out, with...)
	out = append(out, html[end:]...)
	return out
}
