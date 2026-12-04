package main

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var (
	rawTagPattern       = regexp.MustCompile(`^\s*<\s*(/?)\s*([^>\s/]+)`)
	eventAttrPattern    = regexp.MustCompile(`(?i)(?:^|[\s"'/])on[\p{L}0-9_-]*\s*=`)
	attrURLPattern      = regexp.MustCompile(`(?i)(?:href|src|action|xlink:href)\s*=\s*("[^"]*"|'[^']*'|[^>\s]+)`)
	dangerousContainers = map[string]bool{
		"script": true, "style": true, "iframe": true, "object": true,
		"embed": true, "svg": true, "math": true, "form": true,
	}
)

type inlineContext struct {
	findings []finding
	nextID   int
	line     int
	inLink   bool
}

func renderInline(text string, ctx *inlineContext) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		switch text[i] {
		case '`':
			if end := strings.IndexByte(text[i+1:], '`'); end >= 0 {
				content := text[i+1 : i+1+end]
				out.WriteString("<code>")
				out.WriteString(html.EscapeString(content))
				out.WriteString("</code>")
				i += end + 2
				continue
			}
			out.WriteString("`")
			i++
		case '!':
			if i+1 < len(text) && text[i+1] == '[' {
				rendered, next := renderLink(text, i+1, ctx, true)
				out.WriteString(rendered)
				i = next
				continue
			}
			out.WriteString("!")
			i++
		case '[':
			if !ctx.inLink {
				rendered, next := renderLink(text, i, ctx, false)
				out.WriteString(rendered)
				i = next
				continue
			}
			out.WriteString("[")
			i++
		case '<':
			if rendered, consumed := renderRawHTML(text[i:], ctx); consumed > 0 {
				out.WriteString(rendered)
				i += consumed
				continue
			}
			out.WriteString("&lt;")
			i++
		case '*':
			width := 1
			if i+1 < len(text) && text[i+1] == '*' {
				width = 2
			}
			marker := strings.Repeat("*", width)
			if end := strings.Index(text[i+width:], marker); end > 0 {
				content := text[i+width : i+width+end]
				tag := "em"
				if width == 2 {
					tag = "strong"
				}
				out.WriteString("<" + tag + ">")
				out.WriteString(renderInline(content, ctx))
				out.WriteString("</" + tag + ">")
				i += width + end + width
				continue
			}
			out.WriteString(marker)
			i += width
		case '_':
			if end := strings.IndexByte(text[i+1:], '_'); end > 0 {
				content := text[i+1 : i+1+end]
				out.WriteString("<em>")
				out.WriteString(renderInline(content, ctx))
				out.WriteString("</em>")
				i += end + 2
				continue
			}
			out.WriteString("_")
			i++
		case '\\':
			if i+1 < len(text) {
				out.WriteString(html.EscapeString(text[i+1 : i+2]))
				i += 2
				continue
			}
			out.WriteString("\\")
			i++
		default:
			next := nextInlineSpecial(text, i+1)
			out.WriteString(html.EscapeString(text[i:next]))
			i = next
		}
	}
	return out.String()
}

func nextInlineSpecial(text string, start int) int {
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '`', '!', '[', '<', '*', '_', '\\':
			return i
		}
	}
	return len(text)
}

func renderLink(text string, open int, ctx *inlineContext, image bool) (string, int) {
	labelEnd := findClosing(text, open, '[', ']')
	if labelEnd < 0 || labelEnd+1 >= len(text) || text[labelEnd+1] != '(' {
		if image {
			return "![", open + 2
		}
		return "[", open + 1
	}
	destEnd := findClosing(text, labelEnd+1, '(', ')')
	if destEnd < 0 {
		if image {
			return "![", open + 2
		}
		return "[", open + 1
	}
	label := text[open+1 : labelEnd]
	destination := parseDestination(text[labelEnd+2 : destEnd])
	safeHref, reason := sanitizeURL(destination)
	if safeHref == "" {
		ctx.add("dangerous-url", "high", fmt.Sprintf("已拦截危险链接目标（%s）", reason), destination,
			"渲染为不可点击文本")
		labelHTML := renderInline(label, ctx)
		if image {
			labelHTML = html.EscapeString(stripTags(labelHTML))
		}
		return `<span class="blocked-link" data-reason="unsafe-url">` + labelHTML + `</span>`, destEnd + 1
	}
	if image {
		ctx.add("image", "info", "图片语法已降级为安全文本链接", destination, "移除图片加载")
		return `<a class="safe-link" href="` + html.EscapeString(safeHref) +
			`" target="_blank" rel="noopener noreferrer nofollow">` + renderInline(label, ctx) + `</a>`, destEnd + 1
	}
	ctx.inLink = true
	labelHTML := renderInline(label, ctx)
	ctx.inLink = false
	return `<a class="safe-link" href="` + html.EscapeString(safeHref) +
		`" target="_blank" rel="noopener noreferrer nofollow">` + labelHTML + `</a>`, destEnd + 1
}

func findClosing(text string, open int, openChar, closeChar byte) int {
	depth := 0
	for i := open; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case openChar:
			depth++
		case closeChar:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parseDestination(raw string) string {
	destination := strings.TrimSpace(raw)
	if destination == "" {
		return ""
	}
	if destination[0] == '<' {
		if end := strings.IndexByte(destination, '>'); end > 0 {
			destination = destination[1:end]
		}
	} else if cut := strings.IndexAny(destination, " \t\r\n"); cut > 0 {
		destination = destination[:cut]
	}
	return strings.Trim(strings.TrimSpace(destination), `"'`)
}

func renderRawHTML(text string, ctx *inlineContext) (string, int) {
	if strings.HasPrefix(text, "<!--") {
		if end := strings.Index(text, "-->"); end >= 0 {
			ctx.add("html-comment", "medium", "已移除 HTML 注释", "<!-- -->", "删除")
			return "", end + 3
		}
	}
	close := strings.IndexByte(text, '>')
	if close < 0 {
		return "", 0
	}
	tagText := text[:close+1]
	match := rawTagPattern.FindStringSubmatch(tagText)
	if match == nil {
		return "", 0
	}
	closing := strings.TrimSpace(match[1]) == "/"
	name := strings.ToLower(match[2])
	original := tagText
	if closing {
		ctx.add("raw-html", "medium", fmt.Sprintf("已移除原始 HTML </%s> 标签", name), original, "仅保留 Markdown 白名单")
		return "", close + 1
	}
	ctx.add("raw-html", "medium", fmt.Sprintf("已移除原始 HTML <%s> 标签", name), original, "仅保留 Markdown 白名单")
	if eventAttrPattern.MatchString(tagText) {
		ctx.add("event-attribute", "high", fmt.Sprintf("已移除 <%s> 的内联事件属性", name), original, "删除 on* 属性")
	}
	if attr := attrURLPattern.FindStringSubmatch(tagText); attr != nil {
		if _, reason := sanitizeURL(html.UnescapeString(strings.Trim(attr[1], `"'`))); reason != "" {
			ctx.add("dangerous-url", "high", fmt.Sprintf("已移除 <%s> 的危险 URL（%s）", name, reason), original, "删除链接或资源 URL")
		}
	}
	if dangerousContainers[name] {
		ctx.add("script-tag", "critical", fmt.Sprintf("已移除危险 <%s> 元素及其内容", name), original, "整段删除")
		closing := "</" + name + ">"
		if end := strings.Index(strings.ToLower(text), closing); end >= 0 {
			return "", end + len(closing)
		}
	}
	return "", close + 1
}

func (ctx *inlineContext) add(kind, severity, message, original, action string) {
	ctx.nextID++
	ctx.findings = append(ctx.findings, finding{
		ID:       fmt.Sprintf("F-%03d", ctx.nextID),
		Kind:     kind,
		Severity: severity,
		Line:     ctx.line,
		Message:  message,
		Original: truncate(original, 180),
		Action:   action,
	})
}

func sanitizeURL(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "empty-url"
	}
	decoded := trimmed
	for range 16 {
		next := html.UnescapeString(decoded)
		if unescaped, err := url.PathUnescape(next); err == nil {
			next = unescaped
		}
		if next == decoded {
			break
		}
		decoded = next
	}
	if hasControlCharacter(decoded) {
		return "", "control-characters"
	}
	normalized := strings.TrimFunc(decoded, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})
	if normalized == "" {
		return "", "empty-url"
	}
	if strings.HasPrefix(normalized, "#") {
		return raw, ""
	}
	schemeEnd := strings.IndexByte(normalized, ':')
	if schemeEnd < 0 {
		return "", "relative-or-unknown-url"
	}
	scheme := strings.ToLower(normalized[:schemeEnd])
	var cleaned strings.Builder
	for _, r := range scheme {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			continue
		}
		cleaned.WriteRune(r)
	}
	scheme = cleaned.String()
	switch scheme {
	case "http", "https":
		if strings.HasPrefix(strings.ToLower(normalized), scheme+"://") {
			return raw, ""
		}
		return "", "invalid-http-url"
	case "mailto":
		return raw, ""
	case "javascript", "vbscript", "data", "file", "blob", "about", "filesystem", "chrome":
		return "", "blocked-scheme:" + scheme
	default:
		return "", "scheme-not-allowed:" + truncate(scheme, 32)
	}
}

func hasControlCharacter(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func stripTags(value string) string {
	var out strings.Builder
	inTag := false
	for _, r := range value {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' && inTag {
			inTag = false
			continue
		}
		if !inTag {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}
