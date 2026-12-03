package scanner

import (
	"regexp"
	"sort"
)

var closeTagRe = regexp.MustCompile(`(?is)</([a-z][a-z0-9]*)\s*>`)

// edit is one precomputed byte-range replacement. All edits are computed
// against the original document, then applied strictly from right to left so
// earlier offsets stay valid.
type edit struct {
	start, end int
	with       []byte
}

// planEdits computes all edits for selected issues without mutating html.
// Each opening tag is handled atomically: either removed together with its
// selected whole-element issue, or rebuilt once with every in-tag fix merged.
func planEdits(html []byte, fixes []Issue, selected map[int]bool) []edit {
	edits := []edit{}
	spans := tagSpans(html)

	consumed := map[int]bool{} // issue IDs already handled inside a tag
	neutralizedForms := map[int]bool{}

	for _, span := range spans {
		start, end := span[0], span[1]
		inTag := []Issue{}
		removesWholeTag := false
		neutralizesForm := false
		for _, is := range fixes {
			if !selected[is.ID] {
				continue
			}
			if is.Start >= start && is.End <= end {
				inTag = append(inTag, is)
				consumed[is.ID] = true
				if (is.Action == ActionRemoveTag || is.Action == ActionRemoveContents) &&
					is.Start == start && is.End == end {
					removesWholeTag = true
				}
				if is.Category == CategoryForm && is.Action == ActionNeutralizeTag {
					neutralizesForm = true
				}
			}
		}
		if len(inTag) == 0 {
			continue
		}
		if removesWholeTag {
			edits = append(edits, edit{start: start, end: end, with: nil})
			name := tagNameAt(html, start)
			if close, ok := closingTagSpan(html, name); ok {
				edits = append(edits, edit{start: close[0], end: close[1], with: nil})
			}
			continue
		}
		if neutralizesForm {
			neutralizedForms[start] = true
		}
		edits = append(edits, edit{
			start: start, end: end,
			with: rebuildTag(html, start, end, selected, inTag),
		})
	}

	// Convert closing tags of neutralized <form> elements into </div> so the
	// markup stays balanced and no executable form wrapper survives.
	if len(neutralizedForms) > 0 {
		for _, m := range closeFormRe.FindAllSubmatchIndex(html, -1) {
			edits = append(edits, edit{start: m[0], end: m[1], with: []byte("</div>")})
		}
	}

	// Issues not contained in an opening tag (multi-line script/style blocks,
	// style-body declarations). Whole-element blocks are removed; the rest
	// are direct range replacements.
	for _, is := range fixes {
		if !selected[is.ID] || consumed[is.ID] {
			continue
		}
		var with []byte
		if is.Action == ActionRewriteURL {
			with = []byte(is.Replacement)
		}
		edits = append(edits, edit{start: is.Start, end: is.End, with: with})
	}
	return edits
}

func tagNameAt(html []byte, start int) string {
	m := tagRe.FindSubmatchIndex(html[start:])
	if m == nil {
		return ""
	}
	return lower(string(html[start+m[2] : start+m[3]]))
}

// closingTagSpan finds the first matching closing tag for an element name
// that begins after offset from. Void elements have no closing tag.
func closingTagSpan(html []byte, name string) ([2]int, bool) {
	if name == "" || isVoidElement(name) {
		return [2]int{}, false
	}
	for _, m := range closeTagRe.FindAllSubmatchIndex(html, -1) {
		if lower(string(html[m[2]:m[3]])) != name {
			continue
		}
		return [2]int{m[0], m[1]}, true
	}
	return [2]int{}, false
}

func isVoidElement(name string) bool {
	switch name {
	case "img", "input", "br", "hr", "meta", "link", "area", "base",
		"col", "embed", "source", "track", "wbr":
		return true
	}
	return false
}

func applyEdits(html []byte, edits []edit) []byte {
	// Descending order keeps every earlier offset valid.
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	out := append([]byte(nil), html...)
	for _, e := range edits {
		if e.start < 0 || e.end > len(out) || e.start > e.end {
			continue
		}
		out = replace(out, e.start, e.end, e.with)
	}
	return out
}
