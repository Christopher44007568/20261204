package html2md

import (
	"strings"
	"unicode"
)

// Parse 把 HTML 片段解析为轻量节点树。解析器面向转换场景做了容错：
// 不实现完整 HTML 插入算法，但能正确处理属性、实体原文、script/style
// 原始文本以及常见的嵌套与未闭合标签。
func Parse(html string) *Node {
	p := &parser{src: html, doc: &Node{Type: Document}}
	p.stack = []*Node{p.doc}
	p.parse()
	return p.doc
}

type parser struct {
	src   string
	pos   int
	doc   *Node
	stack []*Node
}

func (p *parser) cur() *Node { return p.stack[len(p.stack)-1] }

func (p *parser) parse() {
	s := p.src
	for p.pos < len(s) {
		next := strings.IndexByte(s[p.pos:], '<')
		if next < 0 {
			p.addText(s[p.pos:])
			p.pos = len(s)
			break
		}
		start := p.pos + next
		if start > p.pos {
			p.addText(s[p.pos:start])
		}
		p.pos = start
		if !p.tryTag() {
			// 不是标签开头（例如文本中的 “a < b”），把 '<' 当普通文本。
			p.addText("<")
			p.pos++
		}
	}
}

func (p *parser) addText(text string) {
	if text == "" {
		return
	}
	p.cur().Children = append(p.cur().Children, &Node{Type: Text, Text: text, Parent: p.cur()})
}

// tryTag 尝试在当前位置解析一个标签/注释/声明；返回 false 表示这里的 '<' 是文本。
func (p *parser) tryTag() bool {
	s := p.src
	if p.pos+1 >= len(s) {
		return false
	}
	switch {
	case strings.HasPrefix(s[p.pos:], "<!--"):
		end := strings.Index(s[p.pos+4:], "-->")
		if end < 0 {
			p.cur().Children = append(p.cur().Children, &Node{Type: Comment, Text: s[p.pos+4:], Parent: p.cur()})
			p.pos = len(s)
		} else {
			body := s[p.pos+4 : p.pos+4+end]
			p.cur().Children = append(p.cur().Children, &Node{Type: Comment, Text: body, Parent: p.cur()})
			p.pos = p.pos + 4 + end + 3
		}
		return true
	case strings.HasPrefix(s[p.pos:], "<!") || strings.HasPrefix(s[p.pos:], "<?"):
		if gt := strings.IndexByte(s[p.pos:], '>'); gt >= 0 {
			p.pos += gt + 1
		} else {
			p.pos = len(s)
		}
		return true
	case s[p.pos+1] == '/':
		name, newPos, ok := p.readName(p.pos + 2)
		if !ok {
			return false
		}
		p.pos = p.skipToGT(newPos)
		p.closeTag(name)
		return true
	case isNameStart(s[p.pos+1]):
		name, afterName, ok := p.readName(p.pos + 1)
		if !ok {
			return false
		}
		attrs, selfClose, gtPos := p.readAttrs(afterName)
		p.pos = gtPos
		tag := strings.ToLower(name)
		// script/style/textarea/title 是原始文本或 RCDATA：内容直到匹配闭合标签。
		if isRawTextTag(tag) && !selfClose {
			el := p.openElement(tag, attrs)
			p.parseRawText(el, tag)
			return true
		}
		p.openElement(tag, attrs)
		if selfClose || isVoidTag(tag) {
			p.closeTop(tag)
		}
		return true
	default:
		return false
	}
}

func (p *parser) openElement(tag string, attrs []Attr) *Node {
	el := &Node{Type: Element, Tag: tag, Attrs: attrs, Parent: p.cur()}
	p.cur().Children = append(p.cur().Children, el)
	p.stack = append(p.stack, el)
	return el
}

func (p *parser) parseRawText(el *Node, tag string) {
	s := p.src
	open := p.pos // 指向闭合 '>' 之后由调用方保证？调用时 p.pos 已在 '>' 后
	_ = open
	closeSeq := "</" + tag
	idx := strings.ToLower(s[p.pos:])
	rel := strings.Index(idx, closeSeq)
	if rel < 0 {
		el.Children = append(el.Children, &Node{Type: Text, Text: s[p.pos:], Parent: el})
		p.pos = len(s)
		return
	}
	raw := s[p.pos : p.pos+rel]
	el.Children = append(el.Children, &Node{Type: Text, Text: raw, Parent: el})
	closeStart := p.pos + rel
	gt := strings.IndexByte(s[closeStart:], '>')
	if gt < 0 {
		p.pos = len(s)
		return
	}
	p.pos = closeStart + gt + 1
	p.closeTag(tag)
}

func (p *parser) closeTag(name string) {
	name = strings.ToLower(strings.TrimSpace(name))
	for i := len(p.stack) - 1; i >= 1; i-- {
		if p.stack[i].Type == Element && p.stack[i].Tag == name {
			p.stack = p.stack[:i]
			return
		}
	}
}

func (p *parser) closeTop(tag string) {
	if len(p.stack) > 1 && p.cur().Tag == tag {
		p.stack = p.stack[:len(p.stack)-1]
	}
}

// readName 读取标签/属性名，返回名字与名字结束后的位置。
func (p *parser) readName(start int) (string, int, bool) {
	s := p.src
	i := start
	for i < len(s) && isNameChar(s[i]) {
		i++
	}
	if i == start {
		return "", start, false
	}
	return s[start:i], i, true
}

// readAttrs 从名字后位置解析属性，返回属性列表、自闭合标记与 '>' 之后的位置。
func (p *parser) readAttrs(start int) ([]Attr, bool, int) {
	s := p.src
	var attrs []Attr
	i := start
	selfClose := false
	for i < len(s) {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			return attrs, selfClose, i
		}
		if s[i] == '>' {
			return attrs, selfClose, i + 1
		}
		if s[i] == '/' && i+1 < len(s) && s[i+1] == '>' {
			selfClose = true
			return attrs, true, i + 2
		}
		nameStart := i
		for i < len(s) && !isSpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/' {
			i++
		}
		name := strings.ToLower(s[nameStart:i])
		if name == "" {
			i++
			continue
		}
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		val := ""
		if i < len(s) && s[i] == '=' {
			i++
			for i < len(s) && isSpace(s[i]) {
				i++
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				quote := s[i]
				i++
				vStart := i
				for i < len(s) && s[i] != quote {
					i++
				}
				val = s[vStart:i]
				if i < len(s) {
					i++
				}
			} else {
				vStart := i
				for i < len(s) && !isSpace(s[i]) && s[i] != '>' {
					i++
				}
				val = s[vStart:i]
			}
		}
		attrs = append(attrs, Attr{Key: name, Val: val})
	}
	return attrs, selfClose, i
}

func (p *parser) skipToGT(start int) int {
	if gt := strings.IndexByte(p.src[start:], '>'); gt >= 0 {
		return start + gt + 1
	}
	return len(p.src)
}

func isNameStart(b byte) bool {
	return b == '_' || unicode.IsLetter(rune(b)) || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func isNameChar(b byte) bool {
	return isNameStart(b) || b == '-' || b == '.' || b == ':' || b >= '0' && b <= '9'
}

func isSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\f':
		return true
	}
	return false
}

func isVoidTag(tag string) bool {
	switch tag {
	case "area", "base", "br", "col", "embed", "hr", "img", "input",
		"link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}

func isRawTextTag(tag string) bool {
	switch tag {
	case "script", "style", "textarea", "title":
		return true
	}
	return false
}
