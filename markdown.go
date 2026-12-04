package main

import (
	"regexp"
	"strconv"
	"strings"
)

type finding struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Original string `json:"original"`
	Action   string `json:"action"`
}

type blockKind string

const (
	blockHeading   blockKind = "heading"
	blockList      blockKind = "list"
	blockTable     blockKind = "table"
	blockCode      blockKind = "code"
	blockQuote     blockKind = "quote"
	blockParagraph blockKind = "paragraph"
	blockRule      blockKind = "rule"
)

type markdownBlock struct {
	Kind      blockKind
	Raw       string
	StartLine int
	Info      string
}

var (
	atxHeadingPattern = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+|$)(.*)$`)
	unorderedPattern  = regexp.MustCompile(`^ {0,3}([-+*])[ \t]+(.+)$`)
	orderedPattern    = regexp.MustCompile(`^ {0,3}(\d{1,9})[.)][ \t]+(.+)$`)
	fencePattern      = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})([^`]*)$")
	languagePattern   = regexp.MustCompile(`^[A-Za-z0-9_+.-]{0,40}$`)
)

func splitMarkdownBlocks(source string) []markdownBlock {
	text := strings.ReplaceAll(source, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	blocks := make([]markdownBlock, 0, len(lines)/3+1)

	for i := 0; i < len(lines); {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			i++
			continue
		}
		if fence := fencePattern.FindStringSubmatch(line); fence != nil {
			block, next := parseFenceBlock(lines, i, fence)
			blocks = append(blocks, block)
			i = next
			continue
		}
		if heading := atxHeadingPattern.FindStringSubmatch(line); heading != nil {
			blocks = append(blocks, markdownBlock{
				Kind: blockHeading, Raw: heading[2], StartLine: i + 1,
				Info: strconv.Itoa(len(heading[1])),
			})
			i++
			continue
		}
		if i+1 < len(lines) && looksLikeTableHeader(line, lines[i+1]) {
			block, next := parseTableBlock(lines, i)
			blocks = append(blocks, block)
			i = next
			continue
		}
		if unorderedPattern.MatchString(line) || orderedPattern.MatchString(line) {
			block, next := parseListBlock(lines, i)
			blocks = append(blocks, block)
			i = next
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(line, " "), ">") {
			block, next := parseQuoteBlock(lines, i)
			blocks = append(blocks, block)
			i = next
			continue
		}
		if isHorizontalRule(line) {
			blocks = append(blocks, markdownBlock{Kind: blockRule, Raw: line, StartLine: i + 1})
			i++
			continue
		}
		start := i
		var paragraph []string
		for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
			if i > start && startsBlock(lines, i) {
				break
			}
			paragraph = append(paragraph, lines[i])
			i++
		}
		blocks = append(blocks, markdownBlock{
			Kind: blockParagraph, Raw: strings.Join(paragraph, "\n"), StartLine: start + 1,
		})
	}
	return blocks
}

func parseFenceBlock(lines []string, start int, fence []string) (markdownBlock, int) {
	marker := fence[1]
	fenceChar := marker[0]
	fenceLen := len(marker)
	var body []string
	i := start + 1
	for ; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " ")
		if len(trimmed) >= fenceLen && strings.Count(trimmed, string(fenceChar)) >= fenceLen &&
			strings.HasPrefix(trimmed, strings.Repeat(string(fenceChar), fenceLen)) {
			closeLine := strings.TrimSpace(trimmed)
			if strings.Trim(closeLine, string(fenceChar)) == "" {
				i++
				break
			}
		}
		body = append(body, lines[i])
	}
	info := strings.TrimSpace(fence[2])
	if !languagePattern.MatchString(info) {
		info = ""
	}
	return markdownBlock{
		Kind: blockCode, Raw: strings.Join(body, "\n"), StartLine: start + 1, Info: info,
	}, i
}

func parseListBlock(lines []string, start int) (markdownBlock, int) {
	var body []string
	i := start
	ordered := orderedPattern.MatchString(lines[start])
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			break
		}
		if ordered && orderedPattern.MatchString(line) {
			body = append(body, line)
			i++
			continue
		}
		if !ordered && unorderedPattern.MatchString(line) {
			body = append(body, line)
			i++
			continue
		}
		if strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t") {
			if len(body) > 0 {
				body[len(body)-1] += "\n" + strings.TrimSpace(line)
				i++
				continue
			}
		}
		break
	}
	return markdownBlock{Kind: blockList, Raw: strings.Join(body, "\n"), StartLine: start + 1}, i
}

func parseTableBlock(lines []string, start int) (markdownBlock, int) {
	var body []string
	i := start
	for i < len(lines) && strings.TrimSpace(lines[i]) != "" && strings.Contains(lines[i], "|") {
		body = append(body, lines[i])
		i++
	}
	return markdownBlock{Kind: blockTable, Raw: strings.Join(body, "\n"), StartLine: start + 1}, i
}

func parseQuoteBlock(lines []string, start int) (markdownBlock, int) {
	var body []string
	i := start
	for i < len(lines) {
		trimmed := strings.TrimLeft(lines[i], " ")
		if !strings.HasPrefix(trimmed, ">") {
			break
		}
		body = append(body, strings.TrimPrefix(strings.TrimPrefix(trimmed, ">"), " "))
		i++
	}
	return markdownBlock{Kind: blockQuote, Raw: strings.Join(body, "\n"), StartLine: start + 1}, i
}

func startsBlock(lines []string, index int) bool {
	line := lines[index]
	if fencePattern.MatchString(line) || atxHeadingPattern.MatchString(line) ||
		unorderedPattern.MatchString(line) || orderedPattern.MatchString(line) ||
		strings.HasPrefix(strings.TrimLeft(line, " "), ">") || isHorizontalRule(line) {
		return true
	}
	return index+1 < len(lines) && looksLikeTableHeader(line, lines[index+1])
}

func looksLikeTableHeader(header, separator string) bool {
	if !strings.Contains(header, "|") || !strings.Contains(separator, "|") {
		return false
	}
	headerCells := splitTableRow(header)
	separatorCells := splitTableRow(separator)
	if len(headerCells) == 0 || len(headerCells) != len(separatorCells) {
		return false
	}
	for _, cell := range separatorCells {
		cell = strings.TrimSpace(cell)
		if len(cell) < 3 {
			return false
		}
		left := strings.HasPrefix(cell, ":")
		right := strings.HasSuffix(cell, ":")
		cell = strings.Trim(cell, ":")
		if cell == "" || strings.Count(cell, "-") != len(cell) {
			return false
		}
		_ = left
		_ = right
	}
	return true
}

func splitTableRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	cells := strings.Split(line, "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func isHorizontalRule(line string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 3 {
		return false
	}
	marker := trimmed[0]
	if marker != '-' && marker != '*' && marker != '_' {
		return false
	}
	count := 0
	for _, r := range trimmed {
		if r == ' ' || r == '\t' {
			continue
		}
		if byte(r) != marker {
			return false
		}
		count++
	}
	return count >= 3
}
