package scanner

import (
	"regexp"
	"sort"
)

var (
	tagRe       = regexp.MustCompile(`(?is)<([a-z][a-z0-9]*)\b([^>]*)>`)
	attrRe      = regexp.MustCompile(`(?is)([a-zA-Z:_-]+)\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))`)
	scriptBlock = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>|<script\b[^>]*>`)
	styleBlock  = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>`)
	externalURL = regexp.MustCompile(`(?i)https?://[^\s"'<>)]+|//[a-z0-9.-]+\.[a-z]{2,}[^\s"'<>)]*`)
	eventAttrRe = regexp.MustCompile(`(?i)^on[a-z]+$`)
	jsSchemeRe  = regexp.MustCompile(`(?is)^\s*(javascript|vbscript|data:text/html)\s*:`)
	urlAttrs    = map[string]bool{"href": true, "src": true, "action": true, "data": true,
		"poster": true, "background": true, "formaction": true, "cite": true, "codebase": true}
)

type attr struct {
	name       string
	value      string
	start, end int // byte offsets of the full attribute token in the source
}

// Scan runs the complete local check suite. It performs no network I/O.
func Scan(html []byte, rules []Rule) *Report {
	report := &Report{Issues: []Issue{}}

	for _, m := range scriptBlock.FindAllSubmatchIndex(html, -1) {
		start, end := m[0], m[1]
		report.Issues = append(report.Issues, Issue{
			Category: CategoryScript, Severity: SeverityHigh, Start: start, End: end,
			Line: lineAt(html, start), Snippet: snippetOf(html, start, end),
			Title: "内联 <script> 脚本块", Action: ActionRemoveTag, Replacement: "",
			Suggestion: "删除整个 script 块，邮件内容不应包含可执行脚本",
		})
	}

	for _, m := range styleBlock.FindAllSubmatchIndex(html, -1) {
		bodyStart, bodyEnd := m[2], m[3]
		report.Issues = append(report.Issues, checkStyleText(html, m[0], m[1], bodyStart, bodyEnd)...)
	}

	for _, m := range tagRe.FindAllSubmatchIndex(html, -1) {
		tagStart, tagEnd := m[0], m[1]
		nameEnd := m[3]
		tagName := lower(string(html[m[2]:nameEnd]))
		if tagName == "script" || tagName == "style" {
			continue // handled above
		}
		attrs := parseAttrs(html, m[4], m[5])
		report.Issues = append(report.Issues, checkTag(html, tagName, tagStart, tagEnd, attrs)...)
	}

	sort.SliceStable(report.Issues, func(i, j int) bool {
		if report.Issues[i].Start != report.Issues[j].Start {
			return report.Issues[i].Start < report.Issues[j].Start
		}
		return report.Issues[i].End > report.Issues[j].End
	})

	for i := range report.Issues {
		report.Issues[i].ID = i + 1
		res := Evaluate(rules, &report.Issues[i])
		report.Issues[i].Rules = &res
	}
	report.Total = len(report.Issues)
	report.countByCategory()
	return report
}

func parseAttrs(html []byte, attrStart, attrEnd int) []attr {
	out := []attr{}
	if attrStart < 0 {
		return out
	}
	for _, am := range attrRe.FindAllSubmatchIndex(html[attrStart:attrEnd], -1) {
		fullStart := attrStart + am[0]
		fullEnd := attrStart + am[1]
		name := lower(string(html[attrStart+am[2] : attrStart+am[3]]))
		val := ""
		switch {
		case am[6] >= 0:
			val = string(html[attrStart+am[6] : attrStart+am[7]])
		case am[8] >= 0:
			val = string(html[attrStart+am[8] : attrStart+am[9]])
		case am[10] >= 0:
			val = string(html[attrStart+am[10] : attrStart+am[11]])
		}
		out = append(out, attr{name: name, value: val, start: fullStart, end: fullEnd})
	}
	return out
}

func checkTag(html []byte, tag string, start, end int, attrs []attr) []Issue {
	issues := []Issue{}

	switch tag {
	case "iframe", "object", "embed":
		issues = append(issues, Issue{
			Category: CategoryScript, Severity: SeverityHigh, Start: start, End: end,
			Line: lineAt(html, start), Snippet: snippetOf(html, start, end),
			Title: "嵌入式可执行元素 <" + tag + ">", Action: ActionRemoveTag,
			Suggestion: "移除 " + tag + " 元素，改用静态图片或可点击链接展示内容",
		})
	case "form":
		issues = append(issues, Issue{
			Category: CategoryForm, Severity: SeverityHigh, Start: start, End: end,
			Line: lineAt(html, start), Snippet: snippetOf(html, start, end),
			Title: "邮件内 <form> 表单标签", Action: ActionNeutralizeTag,
			Replacement: neutralOpenTag(html, start, end, "div"),
			Suggestion:  "将 form 改写为无语义 div 并移除 action/method，表单控件将无法提交",
		})
	case "button":
		if !hasAttr(attrs, "type") || attrValue(attrs, "type") == "submit" {
			issues = append(issues, controlIssue(html, tag, start, end,
				"可提交按钮 <button>，确认保留后仍须保持不可执行"))
		}
	case "input":
		if t := attrValue(attrs, "type"); t == "submit" || t == "image" || t == "reset" {
			issues = append(issues, controlIssue(html, tag, start, end,
				"可提交输入控件 <input type="+t+">，确认保留后仍须保持不可执行"))
		}
	}

	for _, a := range attrs {
		issues = append(issues, checkAttr(html, tag, a)...)
	}
	return issues
}

func controlIssue(html []byte, tag string, start, end int, title string) Issue {
	return Issue{
		Category: CategoryForm, Severity: SeverityHigh, Start: start, End: end,
		Line: lineAt(html, start), Snippet: snippetOf(html, start, end),
		Title: title, Action: ActionNeutralizeTag,
		Replacement: neutralOpenTag(html, start, end, tag),
		Suggestion:  "加入 type=\"button\" 与 disabled，控件保留在页面上但不能提交或执行",
	}
}

func hasAttr(attrs []attr, name string) bool {
	for _, a := range attrs {
		if a.name == name {
			return true
		}
	}
	return false
}

func attrValue(attrs []attr, name string) string {
	for _, a := range attrs {
		if a.name == name {
			return a.value
		}
	}
	return ""
}

func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}
