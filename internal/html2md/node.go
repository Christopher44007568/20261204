package html2md

import "strings"

// NodeType 标识节点种类。
type NodeType int

const (
	Document NodeType = iota
	Element
	Text
	Comment
)

// Attr 是一个 HTML 属性；Val 保留原始实体编码，使用时经 html.UnescapeString 解码。
type Attr struct {
	Key string
	Val string
}

// Node 是解析后的轻量 DOM 节点。
type Node struct {
	Type     NodeType
	Tag      string
	Attrs    []Attr
	Text     string
	Children []*Node
	Parent   *Node
}

// Attr 返回属性值与是否存在（键名大小写不敏感）。
func (n *Node) Attr(key string) (string, bool) {
	if n == nil {
		return "", false
	}
	for _, a := range n.Attrs {
		if strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

// HasAttr 判断属性是否存在。
func (n *Node) HasAttr(key string) bool {
	_, ok := n.Attr(key)
	return ok
}

// TextContent 递归拼接节点内全部文本（不解码实体，由调用方决定）。
func (n *Node) TextContent() string {
	var b strings.Builder
	var walk func(*Node)
	walk = func(cur *Node) {
		if cur == nil {
			return
		}
		switch cur.Type {
		case Text:
			b.WriteString(cur.Text)
		case Comment:
			// 注释不进入文本内容
		default:
			for _, c := range cur.Children {
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

// ElementChildren 只返回元素子节点。
func (n *Node) ElementChildren() []*Node {
	var out []*Node
	for _, c := range n.Children {
		if c.Type == Element {
			out = append(out, c)
		}
	}
	return out
}

// FindFirstTag 深度优先返回第一个指定标签的元素。
func (n *Node) FindFirstTag(tag string) *Node {
	if n == nil {
		return nil
	}
	if n.Type == Element && strings.EqualFold(n.Tag, tag) {
		return n
	}
	for _, c := range n.Children {
		if found := c.FindFirstTag(tag); found != nil {
			return found
		}
	}
	return nil
}

// FindTag 返回所有指定标签的元素。
func (n *Node) FindTag(tag string) []*Node {
	var out []*Node
	var walk func(*Node)
	walk = func(cur *Node) {
		if cur == nil {
			return
		}
		if cur.Type == Element && strings.EqualFold(cur.Tag, tag) {
			out = append(out, cur)
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(n)
	return out
}
