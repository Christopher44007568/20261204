package html2md

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"strconv"
	"strings"
)

// Convert 执行完整安全转换管线：解析 → 移除危险/跟踪节点并记录原因 →
// 映射标题/列表/表格/链接/代码块 → 产出 Markdown 与处置报告。
func Convert(input string) Result {
	rep := &Report{}
	doc := Parse(input)

	stats := Stats{InputBytes: len(input), ReasonCounts: map[string]int{}}
	countElements(doc, &stats.ElementsParsed)

	clean(doc, rep)

	root := doc.FindFirstTag("body")
	if root == nil {
		root = doc
	}

	em := &emitter{}
	md := finalizeMarkdown(em.renderContainer(root.Children))

	stats.DroppedNodes = len(rep.Dropped)
	stats.SanitizedAttrs = len(rep.Sanitizations)
	stats.ReasonCounts = rep.ReasonCounts
	if stats.ReasonCounts == nil {
		stats.ReasonCounts = map[string]int{}
	}
	stats.Headings = em.headings
	stats.Lists = em.lists
	stats.Tables = em.tables
	stats.Links = em.links
	stats.Images = em.images
	stats.CodeBlocks = em.codeBlocks
	stats.InlineCodes = em.inlineCodes
	stats.MarkdownChars = len([]rune(md))

	sum := sha256.Sum256([]byte(md))

	return Result{
		OK:            true,
		Engine:        EngineID,
		Markdown:      md,
		Dropped:       orEmpty(rep.Dropped),
		Sanitizations: orEmpty(rep.Sanitizations),
		Stats:         stats,
		Warnings:      []string{},
		Fingerprint:   "sha256:" + hex.EncodeToString(sum[:]),
	}
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func countElements(n *Node, count *int) {
	for _, c := range n.Children {
		if c.Type == Element {
			*count++
			countElements(c, count)
		}
	}
}

func finalizeMarkdown(s string) string {
	s = strings.TrimSpace(s)
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	if s == "" {
		return ""
	}
	return s + "\n"
}

// emitter 在序列化过程中统计各类语义结构数量。
type emitter struct {
	headings    int
	lists       int
	tables      int
	links       int
	images      int
	codeBlocks  int
	inlineCodes int
}

func (em *emitter) renderContainer(children []*Node) string {
	var chunks []string
	for _, c := range children {
		switch c.Type {
		case Text:
			t := protectLineStarts(strings.TrimSpace(escapeInline(normalizeWS(html.UnescapeString(c.Text)))))
			if t != "" {
				chunks = append(chunks, t)
			}
		case Element:
			b := strings.TrimSpace(em.renderBlock(c))
			if b != "" {
				chunks = append(chunks, b)
			}
		}
	}
	return strings.Join(chunks, "\n\n")
}

func (em *emitter) renderBlock(e *Node) string {
	switch e.Tag {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level := int(e.Tag[1] - '0')
		inner := strings.TrimSpace(protectLineStarts(em.inlineChildren(e.Children)))
		if inner == "" {
			return ""
		}
		em.headings++
		return strings.Repeat("#", level) + " " + inner
	case "p":
		return strings.TrimSpace(protectLineStarts(em.inlineChildren(e.Children)))
	case "blockquote":
		return prefixLines(em.renderContainer(e.Children), ">")
	case "hr":
		return "---"
	case "pre":
		return em.codeBlock(e)
	case "ul", "ol":
		return em.listBlock(e)
	case "table":
		return em.tableBlock(e)
	case "img":
		return em.imageMarkdown(e)
	case "li":
		return "- " + strings.TrimSpace(em.liBody(e))
	default:
		return em.renderContainer(e.Children)
	}
}

func prefixLines(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			lines[i] = strings.TrimRight(prefix, " ")
		} else {
			lines[i] = prefix + " " + line
		}
	}
	return strings.Join(lines, "\n")
}

// ---------- 代码块 ----------

func (em *emitter) codeBlock(pre *Node) string {
	em.codeBlocks++
	code := pre.FindFirstTag("code")
	var content, lang string
	if code != nil {
		content = html.UnescapeString(code.TextContent())
		lang = codeLang(code)
		if lang == "" {
			lang = codeLang(pre)
		}
	} else {
		content = html.UnescapeString(pre.TextContent())
		lang = codeLang(pre)
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	content = strings.TrimPrefix(content, "\n")
	content = strings.TrimSuffix(content, "\n")

	fenceLen := 3
	if run := maxBacktickRun(content); run >= 3 {
		fenceLen = run + 1
	}
	fence := strings.Repeat("`", fenceLen)
	return fence + sanitizeLang(lang) + "\n" + content + "\n" + fence
}

func codeLang(n *Node) string {
	raw, ok := n.Attr("class")
	if !ok {
		if v, ok := n.Attr("data-lang"); ok {
			return sanitizeLang(v)
		}
		return ""
	}
	for _, token := range strings.Fields(raw) {
		for _, prefix := range []string{"language-", "lang-"} {
			if strings.HasPrefix(strings.ToLower(token), prefix) {
				return sanitizeLang(token[len(prefix):])
			}
		}
	}
	return ""
}

func sanitizeLang(lang string) string {
	var b strings.Builder
	for _, r := range lang {
		if r == '-' || r == '+' || r == '_' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() > 30 {
		return b.String()[:30]
	}
	return b.String()
}

// ---------- 列表 ----------

func (em *emitter) listBlock(l *Node) string {
	ordered := strings.EqualFold(l.Tag, "ol")
	em.lists++
	start := 1
	if ordered {
		if raw, ok := l.Attr("start"); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n >= 0 {
				start = n
			}
		}
	}
	var items []string
	index := 0
	for _, li := range l.Children {
		if li.Type != Element || !strings.EqualFold(li.Tag, "li") {
			continue
		}
		index++
		marker := "- "
		if ordered {
			marker = strconv.Itoa(start+index-1) + ". "
		}
		items = append(items, formatListItem(marker, em.liBody(li)))
	}
	return strings.Join(items, "\n")
}

func (em *emitter) liBody(li *Node) string {
	var parts []string
	for _, c := range li.Children {
		switch c.Type {
		case Text:
			t := strings.TrimSpace(escapeInline(normalizeWS(html.UnescapeString(c.Text))))
			if t != "" {
				parts = append(parts, t)
			}
		case Element:
			switch c.Tag {
			case "ul", "ol":
				parts = append(parts, em.listBlock(c))
			case "p":
				t := strings.TrimSpace(protectLineStarts(em.inlineChildren(c.Children)))
				if t != "" {
					parts = append(parts, t)
				}
			default:
				if b := strings.TrimSpace(em.renderBlock(c)); b != "" {
					parts = append(parts, b)
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

func formatListItem(marker, body string) string {
	lines := strings.Split(body, "\n")
	pad := strings.Repeat(" ", len(marker))
	if isListMarkerLine(lines[0]) {
		out := strings.TrimRight(marker, " ")
		for _, ln := range lines {
			out += "\n" + pad + ln
		}
		return out
	}
	out := marker + lines[0]
	for _, ln := range lines[1:] {
		if strings.TrimSpace(ln) == "" {
			out += "\n"
		} else {
			out += "\n" + pad + ln
		}
	}
	return out
}

func isListMarkerLine(line string) bool {
	t := strings.TrimLeft(line, " ")
	if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || strings.HasPrefix(t, "+ ") {
		return true
	}
	if len(t) > 2 {
		i := 0
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
		}
		if i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')') && i+1 < len(t) && t[i+1] == ' ' {
			return true
		}
	}
	return false
}

// ---------- 表格 ----------

func (em *emitter) tableBlock(t *Node) string {
	em.tables++
	var rows []*Node
	for _, c := range t.Children {
		if c.Type != Element {
			continue
		}
		switch c.Tag {
		case "tr":
			rows = append(rows, c)
		case "thead", "tbody", "tfoot":
			for _, r := range c.Children {
				if r.Type == Element && strings.EqualFold(r.Tag, "tr") {
					rows = append(rows, r)
				}
			}
		}
	}
	if len(rows) == 0 {
		return em.renderContainer(t.Children)
	}

	headerRow := (*Node)(nil)
	if thead := t.FindFirstTag("thead"); thead != nil {
		headerRow = thead.FindFirstTag("tr")
	}
	if headerRow == nil {
		for _, r := range rows {
			if len(cellsOf(r, "th")) > 0 {
				headerRow = r
				break
			}
		}
	}
	if headerRow == nil {
		headerRow = rows[0]
	}

	headerCells := cellsOf(headerRow, "th", "td")
	colCount := len(headerCells)
	for _, r := range rows {
		if n := len(cellsOf(r, "th", "td")); n > colCount {
			colCount = n
		}
	}

	var tableLines []string
	headerMD := make([]string, colCount)
	aligns := make([]string, colCount)
	for i := 0; i < colCount; i++ {
		if i < len(headerCells) {
			headerMD[i] = tableCellMD(em, headerCells[i])
			aligns[i] = cellAlign(headerCells[i])
		}
	}
	tableLines = append(tableLines, "| "+strings.Join(headerMD, " | ")+" |")
	seps := make([]string, colCount)
	for i, al := range aligns {
		switch al {
		case "left":
			seps[i] = ":---"
		case "center":
			seps[i] = ":---:"
		case "right":
			seps[i] = "---:"
		default:
			seps[i] = "---"
		}
	}
	tableLines = append(tableLines, "| "+strings.Join(seps, " | ")+" |")

	for _, r := range rows {
		if r == headerRow {
			continue
		}
		cells := cellsOf(r, "th", "td")
		rowMD := make([]string, colCount)
		for i := 0; i < colCount; i++ {
			if i < len(cells) {
				rowMD[i] = tableCellMD(em, cells[i])
			}
		}
		tableLines = append(tableLines, "| "+strings.Join(rowMD, " | ")+" |")
	}

	table := strings.Join(tableLines, "\n")
	if caption := t.FindFirstTag("caption"); caption != nil {
		if capMD := strings.TrimSpace(em.inlineChildren(caption.Children)); capMD != "" {
			return capMD + "\n\n" + table
		}
	}
	return table
}

func cellsOf(row *Node, tags ...string) []*Node {
	var out []*Node
	for _, c := range row.Children {
		if c.Type != Element {
			continue
		}
		for _, t := range tags {
			if strings.EqualFold(c.Tag, t) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

func cellAlign(cell *Node) string {
	raw, ok := cell.Attr("align")
	if !ok {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "left":
		return "left"
	case "center", "middle":
		return "center"
	case "right":
		return "right"
	}
	return ""
}

func tableCellMD(em *emitter, cell *Node) string {
	s := em.inlineChildren(cell.Children)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = escapeTablePipes(s)
	return strings.TrimSpace(s)
}

// ---------- 图片 ----------

func (em *emitter) imageMarkdown(e *Node) string {
	src, ok := e.Attr("src")
	if !ok || strings.TrimSpace(src) == "" {
		return ""
	}
	if safe, _ := urlSafety("img", "src", src); !safe {
		return ""
	}
	em.images++
	alt := ""
	if a, ok := e.Attr("alt"); ok {
		alt = escapeInline(normalizeWS(html.UnescapeString(a)))
	}
	return "![" + alt + "](" + escapeLinkDestination(html.UnescapeString(src)) + ")"
}
