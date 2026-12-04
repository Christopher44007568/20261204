package html2md

import (
	"html"
	"strings"
)

// inlineChildren 渲染行内内容。代码上下文通过标签分派保证：
// <code>/<pre> 内的文本按字面量输出，绝不做链接或强调映射。
func (em *emitter) inlineChildren(children []*Node) string {
	var b strings.Builder
	for _, c := range children {
		switch c.Type {
		case Text:
			b.WriteString(escapeInline(normalizeWS(html.UnescapeString(c.Text))))
		case Element:
			b.WriteString(em.inlineNode(c))
		}
	}
	return b.String()
}

func (em *emitter) inlineNode(e *Node) string {
	switch e.Tag {
	case "code":
		return em.inlineCode(e)
	case "a":
		return em.link(e)
	case "img":
		return em.imageInline(e)
	case "strong", "b":
		return wrapInline(em.inlineChildren(e.Children), "**")
	case "em", "i":
		return wrapInline(em.inlineChildren(e.Children), "*")
	case "del", "s", "strike":
		return wrapInline(em.inlineChildren(e.Children), "~~")
	case "kbd", "samp", "tt":
		return em.literalCode(e)
	case "br":
		return "  \n"
	case "pre":
		return em.codeBlock(e)
	default:
		// span、mark、sub、sup、q、time 等透明或无语义映射的元素，
		// 只保留其文本内容，避免把标签语法泄漏进 Markdown。
		return em.inlineChildren(e.Children)
	}
}

func wrapInline(inner, mark string) string {
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return ""
	}
	return mark + inner + mark
}

// link 把 <a href> 映射为 [文本](目标)；危险协议在清洗阶段已解包，
// 这里再做一次防御性校验。链接文本可以包含行内代码等行内结构。
func (em *emitter) link(e *Node) string {
	label := strings.TrimSpace(em.inlineChildren(e.Children))
	hrefRaw, hasHref := e.Attr("href")
	if !hasHref {
		return label
	}
	if label == "" {
		return ""
	}
	if safe, _ := urlSafety("a", "href", hrefRaw); !safe {
		return label
	}
	em.links++
	dest := escapeLinkDestination(html.UnescapeString(hrefRaw))
	return "[" + label + "](" + dest + ")"
}

func (em *emitter) imageInline(e *Node) string {
	// imageMarkdown 内部只在成功产出图片语法时计数一次。
	return em.imageMarkdown(e)
}

// inlineCode 渲染行内代码 span：内容原样保留，反引号数量按内容自适应，
// 绝不把其中的 [x](y)、<a> 等文本解释为链接或 HTML。
func (em *emitter) inlineCode(e *Node) string {
	em.inlineCodes++
	return em.literalCode(e)
}

func (em *emitter) literalCode(e *Node) string {
	content := html.UnescapeString(e.TextContent())
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	run := maxBacktickRun(content)
	ticks := strings.Repeat("`", maxInt(1, run+1))
	body := content
	if run > 0 || strings.HasPrefix(body, "`") || strings.HasSuffix(body, "`") ||
		strings.HasPrefix(body, " ") || strings.HasSuffix(body, " ") || strings.Contains(body, "\n") {
		body = " " + body + " "
	}
	return ticks + body + ticks
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
