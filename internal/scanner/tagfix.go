package scanner

import "regexp"

var closeFormRe = regexp.MustCompile(`(?is)</form\s*>`)

// rebuildTag reconstructs the opening tag at [start,end), applying every
// selected issue located inside the tag in one atomic edit. Attribute
// removals and URL rewrites are merged here so overlapping issues can never
// corrupt the markup.
func rebuildTag(html []byte, start, end int, selected map[int]bool, issues []Issue) []byte {
	tagText := string(html[start:end])
	m := tagRe.FindStringSubmatchIndex(tagText)
	if m == nil {
		return html[start:end]
	}
	tagName := lower(tagText[m[2]:m[3]])
	attrStart, attrEnd := start+m[4], start+m[5]
	attrs := parseAttrs(html, attrStart, attrEnd)

	renameTo := ""
	neutralized := false
	kept := []attr{}

	for _, is := range issues {
		if !selected[is.ID] || is.Start < start || is.End > end {
			continue
		}
		if is.Action == ActionNeutralizeTag {
			neutralized = true
			if tagName == "form" {
				renameTo = "div"
			} else {
				renameTo = tagName
			}
		}
	}

	dropAttr := map[int]bool{}
	rewriteAttrByStart := map[int]string{}
	for _, is := range issues {
		if !selected[is.ID] || is.Start < start || is.End > end {
			continue
		}
		if is.Action == ActionRemoveTag && is.Start == start && is.End == end {
			return nil
		}
		switch is.Action {
		case ActionRemoveAttr:
			for _, a := range attrs {
				if a.start >= is.Start && a.end <= is.End {
					dropAttr[a.start] = true
				}
			}
		case ActionRewriteURL:
			rewriteAttrByStart[is.Start] = is.Replacement
		}
	}

	for _, a := range attrs {
		if dropAttr[a.start] {
			continue
		}
		if repl, ok := rewriteAttrByStart[a.start]; ok {
			if name, val, ok2 := splitNameValue(repl); ok2 {
				a.name, a.value = name, val
			}
		}
		if neutralized {
			if a.name == "action" || a.name == "method" || a.name == "formaction" ||
				eventAttrRe.MatchString(a.name) {
				continue
			}
			if a.name == "type" && (a.value == "submit" || a.value == "image" || a.value == "reset") {
				a.value = "button"
			}
		}
		kept = append(kept, a)
	}

	outName := tagName
	if renameTo != "" {
		outName = renameTo
	}
	out := "<" + outName
	hasType := false
	for _, a := range kept {
		if a.name == "type" {
			hasType = true
		}
		out += " " + a.name + `="` + a.value + `"`
	}
	if neutralized {
		if (outName == "button" || outName == "input") && !hasType {
			out += ` type="button"`
		}
		out += ` disabled="disabled"`
	}
	out += ">"
	return []byte(out)
}

func splitNameValue(token string) (name, value string, ok bool) {
	eq := -1
	for i := 0; i < len(token); i++ {
		if token[i] == '=' {
			eq = i
			break
		}
	}
	if eq <= 0 {
		return "", "", false
	}
	name = token[:eq]
	v := token[eq+1:]
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		v = v[1 : len(v)-1]
	}
	return name, v, true
}

// tagSpans returns byte spans of every opening HTML tag.
func tagSpans(html []byte) [][2]int {
	spans := [][2]int{}
	for _, m := range tagRe.FindAllSubmatchIndex(html, -1) {
		spans = append(spans, [2]int{m[0], m[1]})
	}
	return spans
}
