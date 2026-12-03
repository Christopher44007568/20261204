package scanner

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	dangerousDeclRe = regexp.MustCompile(`(?is)(expression\s*\(|behavior\s*:|-moz-binding|@import|url\s*\(\s*['"]?\s*(https?:)?//|position\s*:\s*fixed)`)
	trackingHostRe  = regexp.MustCompile(`(?i)(track|pixel|beacon|analytics|open-?rate|log-?open)`)
	zeroSizeRe      = regexp.MustCompile(`(?is)(width\s*=\s*['"]?0|height\s*=\s*['"]?0|display\s*:\s*none|visibility\s*:\s*hidden|opacity\s*:\s*0)`)
)

func checkAttr(html []byte, tag string, a attr) []Issue {
	issues := []Issue{}

	if eventAttrRe.MatchString(a.name) {
		issues = append(issues, Issue{
			Category: CategoryScript, Severity: SeverityHigh, Start: a.start, End: a.end,
			Line: lineAt(html, a.start), Snippet: snippetOf(html, a.start, a.end),
			Title: "事件处理器属性 " + a.name, Action: ActionRemoveAttr,
			Suggestion: "删除 " + a.name + " 属性，邮件中不存在可信的内联事件处理",
		})
	}

	if jsSchemeRe.MatchString(a.value) {
		issues = append(issues, Issue{
			Category: CategoryScript, Severity: SeverityHigh, Start: a.start, End: a.end,
			Line: lineAt(html, a.start), Snippet: snippetOf(html, a.start, a.end),
			Title: "可执行 URL 协议（" + a.name + "）", Action: ActionRemoveAttr,
			Suggestion: "删除使用 javascript:/vbscript:/data:text/html 的属性",
		})
	}

	if a.name == "style" && dangerousDeclRe.MatchString(a.value) {
		hits := dangerousDeclRe.FindAllString(a.value, -1)
		issues = append(issues, Issue{
			Category: CategoryDangerousCSS, Severity: SeverityMedium,
			Start: a.start, End: a.end, Line: lineAt(html, a.start),
			Snippet:    snippetOf(html, a.start, a.end),
			Title:      "内联 style 含危险声明: " + strings.Join(hits, ", "),
			Action:     ActionRemoveAttr,
			Suggestion: "移除 expression/behavior/@import/外部 url()/fixed 定位等危险样式",
		})
	}

	if urlAttrs[a.name] {
		// Executable schemes are handled as script issues above; they are
		// not external network resources.
		if jsSchemeRe.MatchString(a.value) {
			return issues
		}
		// Local/non-network placeholders must never be treated as external.
		if isLocalScheme(a.value) {
			return issues
		}
		issues = append(issues, externalOrTracking(html, tag, a))
	}

	if isTrackingSignal(tag, a) {
		issues = append(issues, Issue{
			Category: CategoryTracking, Severity: SeverityHigh,
			Start: a.start, End: a.end, Line: lineAt(html, a.start),
			Snippet: snippetOf(html, a.start, a.end),
			Title:   "不可见跟踪信号（属性 " + a.name + "）", Action: ActionRemoveAttr,
			Suggestion: "删除隐藏/零尺寸跟踪相关属性，避免静默回传收件人信息",
		})
	}
	return issues
}

// externalOrTracking separates invisible tracking from ordinary external
// resources: a tracking host or zero-size/hidden image is marked tracking,
// every other remote URL is marked external_link.
func externalOrTracking(html []byte, tag string, a attr) Issue {
	tracking := trackingHostRe.MatchString(a.value) ||
		(tag == "img" && zeroSizeRe.MatchString(string(html[a.start:a.end])))
	base := Issue{
		Start: a.start, End: a.end, Line: lineAt(html, a.start),
		Snippet: snippetOf(html, a.start, a.end),
		Action:  ActionRewriteURL, Replacement: rewriteAttr(a),
	}
	if tracking {
		base.Category = CategoryTracking
		base.Severity = SeverityHigh
		base.Title = "不可见跟踪资源（" + a.name + " 指向跟踪端点）"
		base.Suggestion = "删除跟踪像素或替换为本地占位资源，禁止静默请求"
		return base
	}
	base.Category = CategoryExternal
	base.Severity = SeverityMedium
	base.Title = "外部资源/链接（" + tag + "@" + a.name + "）"
	base.Suggestion = "将远程地址改写为本地占位，或转为说明文字由用户手动访问"
	return base
}

func isTrackingSignal(tag string, a attr) bool {
	if tag == "input" && a.name == "type" && a.value == "hidden" {
		return true
	}
	if a.name == "name" && trackingHostRe.MatchString(a.value) {
		return true
	}
	return false
}

func checkStyleText(html []byte, tagStart, tagEnd, bodyStart, bodyEnd int) []Issue {
	issues := []Issue{}
	body := html[bodyStart:bodyEnd]
	locs := dangerousDeclRe.FindAllIndex(body, -1)
	if len(locs) > 0 {
		issues = append(issues, Issue{
			Category: CategoryDangerousCSS, Severity: SeverityMedium,
			Start: tagStart, End: tagEnd, Line: lineAt(html, tagStart),
			Snippet: snippetOf(html, tagStart, tagEnd),
			Title:   "<style> 块含 " + strconv.Itoa(len(locs)) + " 处危险声明，建议整块移除",
			Action:  ActionRemoveTag, Replacement: "",
			Suggestion: "移除含 expression/behavior/@import/外部 url()/fixed 的 style 块",
		})
		return issues
	}
	for _, m := range externalURL.FindAllIndex(body, -1) {
		start, end := bodyStart+m[0], bodyStart+m[1]
		issues = append(issues, Issue{
			Category: CategoryExternal, Severity: SeverityMedium,
			Start: start, End: end, Line: lineAt(html, start),
			Snippet: snippetOf(html, start, end),
			Title:   "<style> 中的外部 URL", Action: ActionRewriteURL,
			Replacement: `"about:blank"`,
			Suggestion:  "移除 CSS 中的远程地址，避免邮件渲染时自动发起请求",
		})
	}
	return issues
}

func rewriteAttr(a attr) string {
	return a.name + `="about:blank"`
}

var localSchemeRe = regexp.MustCompile(`(?is)^\s*(about:blank|mailto:|tel:|data:image/(png|jpeg|gif|svg\+xml)|cid:|#)`)

func isLocalScheme(v string) bool {
	return localSchemeRe.MatchString(v) || v == ""
}
