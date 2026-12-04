package html2md

import (
	"regexp"
	"strings"
)

// escapeInline 对普通正文文本做单次 Markdown 内联转义。
// 输入是已经过 HTML 实体解码的文本，因此每个字符只转义一次，
// 重复转换同一输入不会累积反斜杠（不会加倍转义）。
func escapeInline(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '`':
			b.WriteString("\\`")
		case '*':
			b.WriteString(`\*`)
		case '_':
			b.WriteString(`\_`)
		case '[':
			b.WriteString(`\[`)
		case ']':
			b.WriteString(`\]`)
		case '~':
			b.WriteString(`\~`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var lineMarkerRe = regexp.MustCompile(`^(\s*)(#{1,6})(\s)`)
var quoteMarkerRe = regexp.MustCompile(`^(\s*)(>)([\s]?)`)
var bulletMarkerRe = regexp.MustCompile(`^(\s*)([-*+])(\s+)`)
var orderedMarkerRe = regexp.MustCompile(`^(\s*)(\d+)([.)])(\s+)`)
var fenceMarkerRe = regexp.MustCompile(`^(\s*)(` + "`{3,}|~{3,}" + `)`)

// protectLineStarts 转义用户文本行首可能被误认为块级语法的标记。
func protectLineStarts(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if m := lineMarkerRe.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + `\` + m[2] + m[3] + strings.TrimPrefix(line, m[0])
			continue
		}
		if m := quoteMarkerRe.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + `\>` + m[3] + strings.TrimPrefix(line, m[0])
			continue
		}
		if m := orderedMarkerRe.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + m[2] + `\` + m[3] + m[4] + strings.TrimPrefix(line, m[0])
			continue
		}
		if m := bulletMarkerRe.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + `\` + m[2] + m[3] + strings.TrimPrefix(line, m[0])
			continue
		}
		if m := fenceMarkerRe.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + `\` + m[2] + strings.TrimPrefix(line, m[0])
			continue
		}
		if isHRMarkerLine(line) {
			lines[i] = `\` + line
		}
	}
	return strings.Join(lines, "\n")
}

// isHRMarkerLine 判断用户文本行是否形似水平线（---、***、___ 或带空格的 - - -）。
func isHRMarkerLine(line string) bool {
	dash, star, under := 0, 0, 0
	for _, r := range line {
		switch r {
		case '-':
			dash++
		case '*':
			star++
		case '_':
			under++
		case ' ', '\t':
			// 允许标记之间的空白
		default:
			return false
		}
	}
	return dash >= 3 || star >= 3 || under >= 3
}

// normalizeWS 把连续空白（含换行/制表）折叠为单个空格，但保留文本节点
// 两端的空格信息，供行内元素之间的间距拼接使用。
func normalizeWS(s string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			if !prevSpace {
				b.WriteByte(' ')
			}
			prevSpace = true
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func collapseWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// escapeLinkDestination 转义链接目标中会破坏 Markdown 链接结构的字符。
func escapeLinkDestination(u string) string {
	u = strings.TrimSpace(u)
	var b strings.Builder
	for _, r := range u {
		switch r {
		case ' ':
			b.WriteString("%20")
		case ')':
			b.WriteString(`\)`)
		case '\n', '\r', '\t':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// maxBacktickRun 返回字符串中最长的连续反引号数量。
func maxBacktickRun(s string) int {
	max, cur := 0, 0
	for _, r := range s {
		if r == '`' {
			cur++
			if cur > max {
				max = cur
			}
		} else {
			cur = 0
		}
	}
	return max
}

// escapeTablePipes 只转义行内代码 span 之外的竖线；
// 代码中的 “|” 必须保持字面量（GFM 表格切分也识别代码 span）。
func escapeTablePipes(s string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) {
			b.WriteByte(s[i])
			b.WriteByte(s[i+1])
			i += 2
			continue
		}
		if s[i] == '`' {
			run := 0
			for i+run < len(s) && s[i+run] == '`' {
				run++
			}
			j := i + run
			closeEnd := -1
			for j < len(s) {
				if s[j] == '`' {
					r2 := 0
					for j+r2 < len(s) && s[j+r2] == '`' {
						r2++
					}
					if r2 == run {
						closeEnd = j + r2
						break
					}
					j += r2
				} else {
					j++
				}
			}
			if closeEnd >= 0 {
				b.WriteString(s[i:closeEnd])
				i = closeEnd
				continue
			}
			b.WriteString(s[i : i+run])
			i += run
			continue
		}
		if s[i] == '|' {
			b.WriteString(`\|`)
			i++
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
