package scanner

// neutralOpenTag rebuilds the opening tag at [start,end) using newName,
// dropping executable/action attributes so the surviving control cannot
// submit or run code. This is the single source of neutralized markup and
// is used by both preview and confirmed fixes.
func neutralOpenTag(html []byte, start, end int, newName string) string {
	tagText := string(html[start:end])
	m := tagRe.FindStringSubmatchIndex(tagText)
	if m == nil {
		return tagText
	}
	tag := lower(tagText[m[2]:m[3]])
	attrs := parseAttrs(html, start+m[4], start+m[5])

	drop := map[string]bool{
		"action": true, "method": true, "formaction": true,
		"onclick": true, "onsubmit": true,
	}
	kept := []attr{}
	seenType := false
	for _, a := range attrs {
		if eventAttrRe.MatchString(a.name) || drop[a.name] {
			continue
		}
		if a.name == "type" {
			seenType = true
			if tag == "input" || tag == "button" {
				a.value = "button"
			}
		}
		kept = append(kept, a)
	}

	out := "<" + newName
	for _, a := range kept {
		out += " " + a.name + `="` + a.value + `"`
	}
	if newName == "button" || (newName == "input" && !seenType) {
		out += ` type="button"`
	}
	out += ` disabled="disabled">`
	return out
}
