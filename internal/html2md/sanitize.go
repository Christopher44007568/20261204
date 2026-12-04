package html2md

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

var (
	schemeRe      = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.\-]*):`)
	markerRe      = regexp.MustCompile(`(^|[^a-z0-9])(track(?:ing)?|pixel|beacon|analytics|googletagmanager|google-?analytics|gtm|__ga|telemetry|collect)([^a-z0-9]|$)`)
	trackingURLRe = regexp.MustCompile(`(?i)(/track|/tracking|/pixel|/beacon|/collect|/analytics|googletagmanager|google-analytics|/ga/|/events?)`)
	styleDeclRe   = regexp.MustCompile(`(?i)([a-z\-]+)\s*:\s*([^;]+)`)
)

// clean 原地清洗树：移除危险/跟踪节点并记录原因，净化属性。
func clean(n *Node, rep *Report) {
	var kept []*Node
	for _, c := range n.Children {
		switch c.Type {
		case Comment:
			continue
		case Text:
			kept = append(kept, c)
			continue
		}

		if code, reason, category, ok := decideDrop(c); ok {
			rep.addNode(DropRecord{
				Category:   category,
				ReasonCode: code,
				Reason:     reason,
				Tag:        c.Tag,
				Path:       cssPath(c),
				Snippet:    snippetOf(c),
			})
			continue
		}

		clean(c, rep)
		action, rec := sanitizeSelf(c, rep)
		switch action {
		case actionDrop:
			rep.addNode(rec)
			continue
		case actionUnwrap:
			rep.addNode(rec)
			kept = append(kept, c.Children...)
			continue
		}
		kept = append(kept, c)
	}
	n.Children = kept
}

type selfAction int

const (
	actionKeep selfAction = iota
	actionDrop
	actionUnwrap
)

// decideDrop 依据标签与可见性/跟踪特征判断节点是否应整体移除。
func decideDrop(e *Node) (code, reason, category string, ok bool) {
	switch e.Tag {
	case "script":
		return "dangerous-script", "`<script>` 包含可执行脚本，转换前整体移除（脚本文本不会进入 Markdown）", "dangerous", true
	case "iframe", "frame":
		return "dangerous-frame", "内嵌框架 `<" + e.Tag + ">` 可加载任意来源页面，按危险节点移除", "dangerous", true
	case "object", "embed", "applet":
		return "dangerous-plugin", "插件/嵌入对象 `<" + e.Tag + ">` 可执行代码或加载外部内容，整体移除", "dangerous", true
	case "svg":
		return "dangerous-svg", "内联 `<svg>` 可携带脚本与事件处理器，按危险节点移除", "dangerous", true
	case "link", "meta", "base":
		return "dangerous-head-meta", "头部元数据节点 `<" + e.Tag + ">` 可劫持资源、改写基准 URL 或触发跳转，移除", "dangerous", true
	case "style":
		return "non-content-style", "`<style>` 是样式定义而非正文，移除（CSS 文本不会泄漏到 Markdown）", "non-content", true
	case "template":
		return "non-content-template", "`<template>` 内容不参与页面渲染，移除", "non-content", true
	case "title":
		return "non-content-title", "`<title>` 是文档元数据，不属于正文内容，移除", "non-content", true
	}

	style := parseStyle(e)
	if e.HasAttr("hidden") {
		return "invisible-hidden", "带 `hidden` 属性，浏览器不渲染该节点，属于不可见内容，移除", "invisible", true
	}
	if strings.EqualFold(strings.TrimSpace(style["display"]), "none") {
		return "invisible-display-none", "内联样式 `display:none` 使节点不可见，按不可见跟踪内容移除", "invisible", true
	}
	if strings.EqualFold(strings.TrimSpace(style["visibility"]), "hidden") {
		return "invisible-visibility-hidden", "内联样式 `visibility:hidden` 使节点不可见，移除", "invisible", true
	}
	if isZeroOpacity(style["opacity"]) {
		return "invisible-opacity-zero", "内联样式 `opacity:0` 使节点完全透明，按不可见内容移除", "invisible", true
	}

	if e.Tag == "img" {
		if w, h, has := elementSize(e, style); has && w > 0 && h > 0 && w <= 2 && h <= 2 {
			return "tracking-pixel-size", "图片尺寸仅 " + formatNum(w) + "×" + formatNum(h) + "，符合 1px 跟踪像素特征，移除", "tracking", true
		}
		if src, ok := e.Attr("src"); ok && trackingURLRe.MatchString(html.UnescapeString(src)) {
			return "tracking-url", "图片 `src` 指向跟踪/采集端点（track/pixel/collect/analytics 等），移除", "tracking", true
		}
		if markerMatches(e) {
			return "tracking-marker", "图片 class/id 含跟踪、像素或统计标记，按跟踪内容移除", "tracking", true
		}
	}
	if isMediaTag(e.Tag) && markerMatches(e) {
		return "tracking-marker", "媒体节点 class/id 含跟踪/像素/统计标记，按不可见跟踪内容移除", "tracking", true
	}
	return "", "", "", false
}

// sanitizeSelf 净化保留节点自身的属性；返回 drop/unwrap 信号与对应原因记录。
func sanitizeSelf(e *Node, rep *Report) (selfAction, DropRecord) {
	keptAttrs := e.Attrs[:0]
	var action selfAction = actionKeep
	var rec DropRecord
	for _, a := range e.Attrs {
		key := strings.ToLower(a.Key)
		if strings.HasPrefix(key, "on") && len(key) > 2 {
			rep.addAttr(DropRecord{
				Category:   "sanitized",
				ReasonCode: "removed-event-handler",
				Reason:     "移除内联事件处理器属性 `" + key + "`：它是脚本注入面，且不会出现在 Markdown 中",
				Tag:        e.Tag,
				Path:       cssPath(e),
				Attribute:  key,
				Value:      truncate(html.UnescapeString(a.Val), 80),
			})
			continue
		}
		if isURLAttr(key) {
			safe, scheme := urlSafety(e.Tag, key, a.Val)
			if !safe {
				if e.Tag == "a" || e.Tag == "area" {
					action = actionUnwrap
					rec = DropRecord{
						Category:   "dangerous",
						ReasonCode: "unsafe-url-scheme",
						Reason:     "链接使用危险协议 `" + scheme + ":`，移除链接外壳（保留可见链接文本）",
						Tag:        e.Tag,
						Path:       cssPath(e),
						Snippet:    snippetOf(e),
					}
					continue
				}
				if e.Tag == "img" && key == "src" {
					action = actionDrop
					rec = DropRecord{
						Category:   "dangerous",
						ReasonCode: "unsafe-resource-url",
						Reason:     "图片资源使用危险协议 `" + scheme + ":`，移除该图片节点",
						Tag:        e.Tag,
						Path:       cssPath(e),
						Snippet:    truncate(html.UnescapeString(a.Val), 100),
					}
					continue
				}
				rep.addAttr(DropRecord{
					Category:   "sanitized",
					ReasonCode: "removed-unsafe-url",
					Reason:     "移除危险 URL 属性 `" + key + "`（协议 `" + scheme + "` 不在允许列表）",
					Tag:        e.Tag,
					Path:       cssPath(e),
					Attribute:  key,
					Value:      truncate(html.UnescapeString(a.Val), 100),
				})
				continue
			}
		}
		keptAttrs = append(keptAttrs, a)
	}
	e.Attrs = keptAttrs
	return action, rec
}

func isURLAttr(key string) bool {
	switch key {
	case "href", "src", "action", "formaction", "poster", "data", "xlink:href", "srcdoc":
		return true
	}
	return false
}

func isMediaTag(tag string) bool {
	switch tag {
	case "img", "input", "picture", "source", "video", "audio", "canvas", "embed", "object":
		return true
	}
	return false
}

// urlSafety 判定 URL 协议是否允许进入 Markdown。
func urlSafety(tag, attr, raw string) (bool, string) {
	u := html.UnescapeString(strings.TrimSpace(raw))
	if u == "" {
		return true, ""
	}
	low := strings.ToLower(u)
	switch {
	case strings.HasPrefix(low, "javascript:"):
		return false, "javascript"
	case strings.HasPrefix(low, "vbscript:"):
		return false, "vbscript"
	case strings.HasPrefix(low, "file:"):
		return false, "file"
	case strings.HasPrefix(low, "data:"):
		if tag == "img" && strings.HasPrefix(low, "data:image/") {
			return true, "data-image"
		}
		return false, "data"
	case strings.HasPrefix(low, "//"):
		return true, "protocol-relative"
	}
	if m := schemeRe.FindStringSubmatch(u); m != nil {
		switch strings.ToLower(m[1]) {
		case "http", "https", "mailto", "tel", "ftp":
			return true, strings.ToLower(m[1])
		default:
			return false, strings.ToLower(m[1])
		}
	}
	return true, "relative"
}

func parseStyle(e *Node) map[string]string {
	out := map[string]string{}
	raw, ok := e.Attr("style")
	if !ok {
		return out
	}
	for _, m := range styleDeclRe.FindAllStringSubmatch(raw, -1) {
		out[strings.ToLower(strings.TrimSpace(m[1]))] = strings.TrimSpace(m[2])
	}
	return out
}

func isZeroOpacity(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	n, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
	if err != nil {
		return false
	}
	return n == 0
}

func elementSize(e *Node, style map[string]string) (float64, float64, bool) {
	w := dimension(e, "width", style)
	h := dimension(e, "height", style)
	if w == 0 && h == 0 {
		return 0, 0, false
	}
	return w, h, true
}

func dimension(e *Node, key string, style map[string]string) float64 {
	if raw, ok := e.Attr(key); ok {
		if n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "px")), 64); err == nil {
			return n
		}
	}
	if raw, ok := style[key]; ok {
		if n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "px")), 64); err == nil {
			return n
		}
	}
	return 0
}

func markerMatches(e *Node) bool {
	hay := strings.ToLower(e.Tag) + " "
	if v, ok := e.Attr("class"); ok {
		hay += html.UnescapeString(v) + " "
	}
	if v, ok := e.Attr("id"); ok {
		hay += html.UnescapeString(v)
	}
	return markerRe.MatchString(hay)
}

// cssPath 生成稳定的 CSS 式路径，便于在原因清单中定位节点。
func cssPath(n *Node) string {
	var parts []string
	for cur := n; cur != nil && cur.Type == Element; cur = cur.Parent {
		seg := cur.Tag
		idx, total := 0, 0
		if cur.Parent != nil {
			for _, sib := range cur.Parent.Children {
				if sib.Type == Element && strings.EqualFold(sib.Tag, cur.Tag) {
					total++
					if sib == cur {
						idx = total
					}
				}
			}
		}
		if total > 1 {
			seg += ":nth-of-type(" + strconv.Itoa(idx) + ")"
		}
		parts = append([]string{seg}, parts...)
	}
	return strings.Join(parts, " > ")
}

func snippetOf(e *Node) string {
	if e == nil {
		return ""
	}
	return truncate(collapseWS(html.UnescapeString(e.TextContent())), 100)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

func formatNum(n float64) string {
	if n == float64(int(n)) {
		return strconv.Itoa(int(n))
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}
