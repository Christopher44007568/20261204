package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
)

type renderResult struct {
	HTML         string
	Sanitized    string
	SourceHash   string
	Findings     []finding
	Fragments    []fragmentStatus
	ReusedBlocks int
}

type cachedFragment struct {
	HTML     string
	Findings []finding
	Summary  string
}

type fragmentCache struct {
	mu      sync.Mutex
	max     int
	entries map[string]cachedFragment
	order   []string
}

func newFragmentCache(max int) *fragmentCache {
	if max < 16 {
		max = 16
	}
	return &fragmentCache{
		max: max, entries: make(map[string]cachedFragment, max),
	}
}

func (c *fragmentCache) render(ctx context.Context, source string) (renderResult, error) {
	blocks := splitMarkdownBlocks(source)
	result := renderResult{
		SourceHash: hashString(source),
		Fragments:  make([]fragmentStatus, 0, len(blocks)),
	}
	var htmlParts []string
	globalFindingID := 0

	for index, block := range blocks {
		if err := ctx.Err(); err != nil {
			return renderResult{}, err
		}
		key := string(block.Kind) + "\x00" + block.Info + "\x00" + block.Raw
		fragment, reused := c.getOrRender(key, block)
		if reused {
			result.ReusedBlocks++
		}
		htmlParts = append(htmlParts, fragment.HTML)
		for _, item := range fragment.Findings {
			globalFindingID++
			item.ID = fmt.Sprintf("F-%03d", globalFindingID)
			result.Findings = append(result.Findings, item)
		}
		status := "rescanned"
		if reused {
			status = "reused"
		}
		result.Fragments = append(result.Fragments, fragmentStatus{
			Index: index, Kind: string(block.Kind), Hash: shortHash(key),
			Status: status, Summary: fragment.Summary,
		})
	}
	if err := ctx.Err(); err != nil {
		return renderResult{}, err
	}
	result.HTML = strings.Join(htmlParts, "\n")
	result.Sanitized = result.HTML
	return result, nil
}

func (c *fragmentCache) getOrRender(key string, block markdownBlock) (cachedFragment, bool) {
	c.mu.Lock()
	if fragment, ok := c.entries[key]; ok {
		c.mu.Unlock()
		return fragment, true
	}
	c.mu.Unlock()

	fragment := renderBlock(block)

	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.entries[key]; ok {
		return existing, true
	}
	c.entries[key] = fragment
	c.order = append(c.order, key)
	for len(c.order) > c.max {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.entries, oldest)
	}
	return fragment, false
}

func renderBlock(block markdownBlock) cachedFragment {
	ctx := inlineContext{line: block.StartLine}
	var rendered string
	var summary string

	switch block.Kind {
	case blockHeading:
		level, err := strconv.Atoi(block.Info)
		if err != nil || level < 1 || level > 6 {
			level = 1
		}
		content := strings.TrimSpace(block.Raw)
		content = strings.TrimSuffix(content, strings.Repeat("#", len(content)-len(strings.TrimRight(content, "#"))))
		rendered = fmt.Sprintf("<h%d>%s</h%d>", level, renderInline(strings.TrimSpace(content), &ctx), level)
	case blockParagraph:
		rendered = "<p>" + renderInline(block.Raw, &ctx) + "</p>"
	case blockQuote:
		rendered = "<blockquote><p>" + renderInline(block.Raw, &ctx) + "</p></blockquote>"
	case blockRule:
		rendered = `<hr class="divider">`
	case blockCode:
		class := ""
		label := "纯文本"
		if block.Info != "" {
			class = ` class="language-` + html.EscapeString(block.Info) + `"`
			label = block.Info
		}
		rendered = `<pre class="code-block" data-language="` + html.EscapeString(label) +
			`"><code` + class + `>` + html.EscapeString(block.Raw) + `</code></pre>`
		summary = "代码围栏仅按纯文本渲染"
	case blockList:
		rendered = renderList(block, &ctx)
		summary = "列表项逐项清洗"
	case blockTable:
		rendered = renderTable(block, &ctx)
		summary = "表格单元格逐格清洗"
	default:
		rendered = "<p>" + renderInline(block.Raw, &ctx) + "</p>"
	}
	return cachedFragment{HTML: rendered, Findings: ctx.findings, Summary: summary}
}

func renderList(block markdownBlock, ctx *inlineContext) string {
	lines := strings.Split(block.Raw, "\n")
	ordered := orderedPattern.MatchString(lines[0])
	openTag, closeTag := "ul", "ul"
	start := ""
	if ordered {
		openTag, closeTag = "ol", "ol"
		if match := orderedPattern.FindStringSubmatch(lines[0]); match != nil {
			if value, err := strconv.Atoi(match[1]); err == nil && value != 1 {
				start = ` start="` + strconv.Itoa(value) + `"`
			}
		}
	}
	var out strings.Builder
	out.WriteString("<" + openTag + start + ">")
	for _, line := range lines {
		var content string
		if ordered {
			if match := orderedPattern.FindStringSubmatch(line); match != nil {
				content = match[2]
			}
		} else if match := unorderedPattern.FindStringSubmatch(line); match != nil {
			content = match[2]
		}
		if content == "" {
			continue
		}
		out.WriteString("<li>")
		out.WriteString(renderInline(content, ctx))
		out.WriteString("</li>")
	}
	out.WriteString("</" + closeTag + ">")
	return out.String()
}

func renderTable(block markdownBlock, ctx *inlineContext) string {
	lines := strings.Split(block.Raw, "\n")
	if len(lines) < 2 {
		return "<p>" + renderInline(block.Raw, ctx) + "</p>"
	}
	headers := splitTableRow(lines[0])
	alignments := tableAlignments(lines[1])
	var out strings.Builder
	out.WriteString(`<div class="table-wrap"><table><thead><tr>`)
	for index, cell := range headers {
		alignClass := ""
		if index < len(alignments) && alignments[index] != "" {
			alignClass = ` class="align-` + alignments[index] + `"`
		}
		out.WriteString("<th" + alignClass + ">")
		out.WriteString(renderInline(cell, ctx))
		out.WriteString("</th>")
	}
	out.WriteString(`</tr></thead><tbody>`)
	for _, line := range lines[2:] {
		cells := splitTableRow(line)
		out.WriteString("<tr>")
		for index, cell := range cells {
			alignClass := ""
			if index < len(alignments) && alignments[index] != "" {
				alignClass = ` class="align-` + alignments[index] + `"`
			}
			out.WriteString("<td" + alignClass + ">")
			out.WriteString(renderInline(cell, ctx))
			out.WriteString("</td>")
		}
		out.WriteString("</tr>")
	}
	out.WriteString(`</tbody></table></div>`)
	return out.String()
}

func tableAlignments(separator string) []string {
	cells := splitTableRow(separator)
	alignments := make([]string, len(cells))
	for index, cell := range cells {
		cell = strings.TrimSpace(cell)
		left := strings.HasPrefix(cell, ":")
		right := strings.HasSuffix(cell, ":")
		switch {
		case left && right:
			alignments[index] = "center"
		case right:
			alignments[index] = "right"
		case left:
			alignments[index] = "left"
		}
	}
	return alignments
}

func hashString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func shortHash(value string) string {
	return hashString(value)[:10]
}
