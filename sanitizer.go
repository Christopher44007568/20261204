package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

type Finding struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

type Check struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Status     string `json:"status"`
	IssueCount int    `json:"issueCount"`
	Message    string `json:"message"`
}

type Viewport struct {
	Width       float64 `json:"width"`
	Height      float64 `json:"height"`
	AspectRatio float64 `json:"aspectRatio"`
	ViewBox     string  `json:"viewBox,omitempty"`
}

type Inspection struct {
	RequestID       string    `json:"requestId"`
	IdempotencyKey  string    `json:"idempotencyKey"`
	FileName        string    `json:"fileName"`
	FileSize        int       `json:"fileSize"`
	SHA256          string    `json:"sha256"`
	Confirmed       bool      `json:"confirmed"`
	SanitizedSVG    string    `json:"sanitizedSvg,omitempty"`
	SanitizedSHA256 string    `json:"sanitizedSha256,omitempty"`
	Checks          []Check   `json:"checks"`
	Findings        []Finding `json:"findings"`
	RemovedNodes    int       `json:"removedNodes"`
	ConfirmedNodes  int       `json:"confirmedNodes"`
	Viewport        Viewport  `json:"viewport"`
	Error           string    `json:"error,omitempty"`
}

type checkAccumulator struct {
	result *Inspection
	index  map[string]int
}

type sanitizeState struct {
	out          strings.Builder
	stack        []string
	rootSeen     bool
	rootClosed   bool
	parseOK      bool
	skipDepth    int
	capture      *styleCapture
	rootViewport Viewport
}

type styleCapture struct {
	name  string
	attrs []xml.Attr
	text  strings.Builder
	depth int
	broke bool
}

func newInspection(fileName string, raw []byte) *Inspection {
	hash := sha256.Sum256(raw)
	checks := []Check{
		{Key: "scripts", Label: "脚本节点", Status: "clear"},
		{Key: "events", Label: "事件处理器", Status: "clear"},
		{Key: "external-images", Label: "外部图片引用", Status: "clear"},
		{Key: "external-fonts", Label: "外部字体引用", Status: "clear"},
		{Key: "embedded-content", Label: "嵌入内容", Status: "clear"},
		{Key: "external-links", Label: "外部导航链接", Status: "clear"},
	}
	return &Inspection{
		FileName: strings.TrimSpace(fileName),
		FileSize: len(raw),
		SHA256:   hex.EncodeToString(hash[:]),
		Checks:   checks,
		Findings: make([]Finding, 0, 8),
		Viewport: Viewport{
			Width:       512,
			Height:      512,
			AspectRatio: 1,
		},
	}
}

func (a *checkAccumulator) add(category, severity, title, detail string) {
	if index, ok := a.index[category]; ok {
		a.result.Checks[index].IssueCount++
		a.result.Checks[index].Status = "remediated"
	}
	if len(a.result.Findings) < 120 {
		a.result.Findings = append(a.result.Findings, Finding{
			ID:       fmt.Sprintf("finding-%02d", len(a.result.Findings)+1),
			Category: category,
			Severity: severity,
			Title:    title,
			Detail:   detail,
		})
	}
}

func InspectSVG(fileName string, raw []byte) *Inspection {
	result := newInspection(fileName, raw)
	if result.FileName == "" {
		result.FileName = "upload.svg"
	}
	if len(raw) == 0 {
		return failInspection(result, "SVG 内容为空")
	}
	if len(raw) > maxUploadBytes {
		return failInspection(result, "SVG 超过 8 MB 限制")
	}

	acc := &checkAccumulator{result: result, index: make(map[string]int, len(result.Checks))}
	for index := range result.Checks {
		acc.index[result.Checks[index].Key] = index
	}

	state := inspectTokens(acc, raw)
	result.Viewport = state.rootViewport
	result.RemovedNodes = countRemoved(result.Findings)
	result.ConfirmedNodes = countStartTags(state.out.String())
	if !state.rootSeen {
		return failInspection(result, "未找到 <svg> 根节点")
	}
	if !state.parseOK || !state.rootClosed {
		return failInspection(result, "SVG 结构不完整，检查已停止；已发现的项目仍保留在明细中")
	}

	safe := state.out.String()
	if safe == "" {
		return failInspection(result, "清洗后没有可确认的节点")
	}
	sanitizedHash := sha256.Sum256([]byte(safe))
	result.SanitizedSVG = safe
	result.SanitizedSHA256 = hex.EncodeToString(sanitizedHash[:])
	result.Confirmed = true
	finalizeChecks(result)
	return result
}

func failInspection(result *Inspection, message string) *Inspection {
	result.Confirmed = false
	result.SanitizedSVG = ""
	result.Error = message
	for index := range result.Checks {
		result.Checks[index].Status = "failed"
		if result.Checks[index].IssueCount > 0 {
			result.Checks[index].Message = fmt.Sprintf("已记录 %d 项，但全量验证未完成", result.Checks[index].IssueCount)
		} else {
			result.Checks[index].Message = "检查未完成"
		}
	}
	return result
}

func finalizeChecks(result *Inspection) {
	for index := range result.Checks {
		check := &result.Checks[index]
		switch check.Status {
		case "remediated":
			check.Message = fmt.Sprintf("已移除或禁用 %d 项风险", check.IssueCount)
		default:
			check.Status = "clear"
			check.Message = "未发现风险"
		}
	}
}

func countRemoved(findings []Finding) int {
	total := 0
	for _, finding := range findings {
		if finding.Category == "events" || finding.Category == "scripts" || finding.Category == "embedded-content" {
			total++
		}
	}
	return total
}

func countStartTags(svg string) int {
	return strings.Count(svg, "<") - strings.Count(svg, "</")
}

func inspectTokens(acc *checkAccumulator, raw []byte) sanitizeState {
	state := sanitizeState{parseOK: true}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	decoder.Strict = true

	for {
		token, err := decoder.Token()
		if err != nil {
			if err != io.EOF {
				state.parseOK = false
			}
			break
		}
		switch typed := token.(type) {
		case xml.StartElement:
			local := strings.ToLower(typed.Name.Local)
			if state.skipDepth > 0 {
				state.skipDepth++
				continue
			}
			if state.capture != nil {
				if local == "style" {
					state.capture.broke = true
				}
				state.capture.depth++
				continue
			}
			if !state.rootSeen {
				if local != "svg" {
					return state
				}
				state.rootSeen = true
				state.rootViewport = parseViewport(typed.Attr)
				cleanAttrs := sanitizeRootAttributes(acc, typed.Attr)
				state.writeRootOpen(cleanAttrs)
				state.stack = append(state.stack, "svg")
				continue
			}
			if state.rootClosed {
				state.parseOK = false
				continue
			}
			if isDroppedElement(local) {
				state.skipDepth = 1
				recordDroppedElement(acc, local)
				continue
			}
			if local == "style" {
				cleanAttrs, _ := sanitizeAttributes(acc, typed.Name.Local, local, typed.Attr)
				state.capture = &styleCapture{name: typed.Name.Local, attrs: cleanAttrs, depth: 1}
				continue
			}
			cleanAttrs := sanitizeAttributesChecked(acc, typed.Name.Local, local, typed.Attr)
			state.writeStart(typed.Name.Local, cleanAttrs)
			state.stack = append(state.stack, typed.Name.Local)
		case xml.EndElement:
			if state.skipDepth > 0 {
				state.skipDepth--
				continue
			}
			if state.capture != nil {
				state.capture.depth--
				if state.capture.depth == 0 {
					flushStyleCapture(acc, &state)
				}
				continue
			}
			if len(state.stack) == 0 {
				if state.rootSeen {
					state.rootClosed = true
				}
				continue
			}
			name := state.stack[len(state.stack)-1]
			state.stack = state.stack[:len(state.stack)-1]
			state.writeEnd(name)
			if len(state.stack) == 0 {
				state.rootClosed = true
			}
		case xml.CharData:
			if state.skipDepth > 0 || state.rootClosed {
				continue
			}
			if state.capture != nil {
				if _, err := state.capture.text.Write(typed); err != nil {
					state.capture.broke = true
				}
				continue
			}
			if len(state.stack) == 0 {
				if strings.TrimSpace(string(typed)) != "" {
					state.parseOK = false
				}
				continue
			}
			state.writeText(string(typed))
		}
	}

	if state.capture != nil {
		state.parseOK = false
	}
	if state.rootSeen && !state.rootClosed {
		state.parseOK = false
	}
	return state
}

func (state *sanitizeState) writeRootOpen(attrs []xml.Attr) {
	state.out.WriteString("<svg")
	for _, attr := range attrs {
		name := outputAttributeName(attr)
		if name == "" || name == "xmlns" {
			continue
		}
		state.writeAttribute(name, attr.Value)
	}
	state.writeAttribute("xmlns", "http://www.w3.org/2000/svg")
	state.out.WriteString(">")
}

func (state *sanitizeState) writeStart(name string, attrs []xml.Attr) {
	state.out.WriteString("<")
	state.out.WriteString(name)
	for _, attr := range attrs {
		attrName := outputAttributeName(attr)
		if attrName == "" || strings.HasPrefix(strings.ToLower(attrName), "xmlns") {
			continue
		}
		state.writeAttribute(attrName, attr.Value)
	}
	state.out.WriteString(">")
}

func (state *sanitizeState) writeEnd(name string) {
	state.out.WriteString("</")
	state.out.WriteString(name)
	state.out.WriteString(">")
}

func (state *sanitizeState) writeText(value string) {
	_ = xml.EscapeText(&state.out, []byte(value))
}

func (state *sanitizeState) writeAttribute(name, value string) {
	state.out.WriteString(" ")
	state.out.WriteString(name)
	state.out.WriteString(`="`)
	_ = xml.EscapeText(&state.out, []byte(value))
	state.out.WriteString(`"`)
}

func outputAttributeName(attr xml.Attr) string {
	space := attr.Name.Space
	local := attr.Name.Local
	if space == "" || space == "xmlns" {
		return local
	}
	if space == "http://www.w3.org/XML/1998/namespace" {
		return "xml:" + local
	}
	return local
}

func sanitizeRootAttributes(acc *checkAccumulator, attrs []xml.Attr) []xml.Attr {
	return sanitizeAttributesChecked(acc, "svg", "svg", attrs)
}

func sanitizeAttributesChecked(acc *checkAccumulator, elementName, context string, attrs []xml.Attr) []xml.Attr {
	clean, _ := sanitizeAttributes(acc, elementName, context, attrs)
	return clean
}

func sanitizeAttributes(acc *checkAccumulator, elementName, context string, attrs []xml.Attr) ([]xml.Attr, bool) {
	clean := make([]xml.Attr, 0, len(attrs))
	for _, attr := range attrs {
		local := strings.ToLower(attr.Name.Local)
		if local == "xmlns" || attr.Name.Space == "xmlns" ||
			local == "base" && attr.Name.Space == "http://www.w3.org/XML/1998/namespace" {
			continue
		}
		if strings.HasPrefix(local, "on") {
			acc.add("events", "high", "事件处理器已移除",
				fmt.Sprintf("<%s> 的 %s 属性已删除", elementName, attr.Name.Local))
			continue
		}
		if local == "href" || local == "src" {
			status := classifyElementURL(attr.Value, context)
			switch status {
			case urlSafe:
				clean = append(clean, attr)
			case urlScript:
				acc.add("scripts", "high", "脚本 URL 已移除",
					fmt.Sprintf("<%s> 的 %s 指向可执行内容", elementName, attr.Name.Local))
			case urlExternalImage:
				acc.add("external-images", "high", "外部图片引用已移除",
					fmt.Sprintf("<%s> 的 %s 不再加载外部资源", elementName, attr.Name.Local))
			case urlExternalFont:
				acc.add("external-fonts", "high", "外部字体引用已移除",
					fmt.Sprintf("<%s> 的 %s 不再加载外部字体", elementName, attr.Name.Local))
			case urlExternalLink:
				acc.add("external-links", "medium", "外部链接已移除",
					fmt.Sprintf("<%s> 的 %s 指向外部地址", elementName, attr.Name.Local))
			}
			continue
		}
		if local == "style" {
			css, changed := sanitizeCSS(acc, attr.Value)
			if strings.TrimSpace(css) == "" {
				continue
			}
			attr.Value = css
			if changed {
				clean = append(clean, attr)
			} else {
				clean = append(clean, attr)
			}
			continue
		}
		if isURLBearingAttribute(local) && strings.Contains(strings.ToLower(attr.Value), "url(") {
			css, changed := sanitizeCSSURLs(acc, attr.Value, elementName)
			if changed {
				attr.Value = css
			}
			if strings.TrimSpace(attr.Value) == "" || attr.Value == "none" {
				continue
			}
		}
		if dangerousValue(attr.Value) {
			acc.add("scripts", "high", "危险属性值已移除",
				fmt.Sprintf("<%s> 的 %s 包含可执行协议", elementName, attr.Name.Local))
			continue
		}
		clean = append(clean, attr)
	}
	return clean, len(clean) != len(attrs)
}

type urlClass int

const (
	urlSafe urlClass = iota
	urlScript
	urlExternalImage
	urlExternalFont
	urlExternalLink
)

func classifyURL(value string) urlClass {
	trimmed := strings.TrimSpace(strings.Trim(value, `"'`))
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return urlSafe
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "vbscript:") ||
		strings.HasPrefix(lower, "data:text/html") || strings.HasPrefix(lower, "data:application/xhtml") {
		return urlScript
	}
	if isSafeRasterData(lower) {
		return urlSafe
	}
	return urlExternalImage
}

func classifyElementURL(value, context string) urlClass {
	status := classifyURL(value)
	if status != urlExternalImage {
		return status
	}
	switch context {
	case "a":
		return urlExternalLink
	case "link", "font-face", "font-face-uri", "font-face-src":
		return urlExternalFont
	default:
		return urlExternalImage
	}
}

func isSafeRasterData(lower string) bool {
	for _, prefix := range []string{
		"data:image/png;", "data:image/png,", "data:image/jpeg;", "data:image/jpeg,",
		"data:image/gif;", "data:image/gif,", "data:image/webp;", "data:image/webp,",
		"data:image/avif;", "data:image/avif,", "data:image/bmp;", "data:image/bmp,",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func dangerousValue(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "javascript:") || strings.Contains(lower, "vbscript:") ||
		strings.Contains(lower, "expression(") || strings.Contains(lower, "data:text/html")
}

func isURLBearingAttribute(local string) bool {
	switch local {
	case "fill", "stroke", "filter", "clip-path", "mask", "marker", "marker-start",
		"marker-mid", "marker-end", "cursor", "color-profile":
		return true
	default:
		return false
	}
}

func isDroppedElement(local string) bool {
	switch local {
	case "script", "foreignobject", "iframe", "object", "embed", "link", "base",
		"form", "input", "button", "textarea", "frame", "frameset", "meta":
		return true
	default:
		return false
	}
}

func recordDroppedElement(acc *checkAccumulator, local string) {
	switch local {
	case "script":
		acc.add("scripts", "high", "脚本节点已移除", "检测到 <script> 子树并整体删除")
	case "foreignobject":
		acc.add("embedded-content", "high", "嵌入 HTML 已移除", "<foreignObject> 子树已整体删除")
	case "iframe", "object", "embed", "frame", "frameset":
		acc.add("embedded-content", "high", "嵌入对象已移除", fmt.Sprintf("<%s> 子树已整体删除", local))
	case "link":
		acc.add("external-fonts", "high", "外部样式表已移除", "<link> 节点已整体删除")
	case "base":
		acc.add("external-links", "high", "URL 基准节点已移除", "<base> 节点可改写相对地址，已删除")
	default:
		acc.add("embedded-content", "medium", "交互式节点已移除", fmt.Sprintf("<%s> 节点已整体删除", local))
	}
}

func flushStyleCapture(acc *checkAccumulator, state *sanitizeState) {
	capture := state.capture
	state.capture = nil
	if capture == nil {
		return
	}
	if capture.broke {
		acc.add("embedded-content", "medium", "异常样式节点已移除", "样式节点结构无效，已整体删除")
		return
	}
	css, changed := sanitizeCSS(acc, capture.text.String())
	if strings.TrimSpace(css) == "" {
		return
	}
	if !changed {
		_ = changed
	}
	state.out.WriteString("<style")
	for _, attr := range capture.attrs {
		name := outputAttributeName(attr)
		if name == "" || strings.HasPrefix(strings.ToLower(name), "xmlns") {
			continue
		}
		state.writeAttribute(name, attr.Value)
	}
	state.out.WriteString(">")
	state.writeText(css)
	state.out.WriteString("</style>")
}

func sanitizeCSS(acc *checkAccumulator, css string) (string, bool) {
	original := css
	css = stripCSSComments(css)
	css = removeImportRules(acc, css)
	css = removeFontFaceRules(acc, css)
	css = stripDangerousCSS(acc, css)
	if strings.TrimSpace(css) == "" {
		return "", original != css
	}
	css = stripExternalCSSURLs(acc, css)
	return css, original != css
}

func stripCSSComments(css string) string {
	var out strings.Builder
	for index := 0; index < len(css); {
		if index+1 < len(css) && css[index] == '/' && css[index+1] == '*' {
			end := strings.Index(css[index+2:], "*/")
			if end < 0 {
				return out.String()
			}
			index += end + 4
			continue
		}
		out.WriteByte(css[index])
		index++
	}
	return out.String()
}

func removeImportRules(acc *checkAccumulator, css string) string {
	var out strings.Builder
	searchFrom := 0
	removed := false
	for {
		index := indexFold(css[searchFrom:], "@import")
		if index < 0 {
			out.WriteString(css[searchFrom:])
			break
		}
		index += searchFrom
		out.WriteString(css[searchFrom:index])
		end := ruleEnd(css, index)
		removed = true
		searchFrom = end
	}
	if removed {
		acc.add("external-fonts", "high", "CSS @import 已移除", "样式表中的远程样式导入已删除")
	}
	return out.String()
}

func removeFontFaceRules(acc *checkAccumulator, css string) string {
	var out strings.Builder
	searchFrom := 0
	removed := false
	for {
		relative := indexFold(css[searchFrom:], "@font-face")
		if relative < 0 {
			out.WriteString(css[searchFrom:])
			break
		}
		index := searchFrom + relative
		out.WriteString(css[searchFrom:index])
		open := strings.IndexByte(css[index:], '{')
		if open < 0 {
			searchFrom = len(css)
			removed = true
			break
		}
		end := balancedBraceEnd(css, index+open)
		searchFrom = end
		removed = true
	}
	if removed {
		acc.add("external-fonts", "high", "@font-face 已移除", "外部字体声明已从样式表中删除")
	}
	return out.String()
}

func stripDangerousCSS(acc *checkAccumulator, css string) string {
	lower := strings.ToLower(css)
	for _, token := range []string{"expression(", "javascript:", "vbscript:", "-moz-binding", "behavior:"} {
		if strings.Contains(lower, token) {
			acc.add("scripts", "high", "危险 CSS 已移除", fmt.Sprintf("样式包含 %s，整段样式已删除", token))
			return ""
		}
	}
	return css
}

func stripExternalCSSURLs(acc *checkAccumulator, css string) string {
	var out strings.Builder
	searchFrom := 0
	for {
		relative := indexFold(css[searchFrom:], "url(")
		if relative < 0 {
			out.WriteString(css[searchFrom:])
			break
		}
		index := searchFrom + relative
		out.WriteString(css[searchFrom:index])
		close := urlParenEnd(css, index+4)
		if close < 0 {
			out.WriteString("none")
			acc.add("external-images", "high", "CSS 外部资源已移除", "无法确认的 url() 引用已禁用")
			break
		}
		target := strings.TrimSpace(css[index+4 : close])
		if classifyURL(target) == urlSafe {
			out.WriteString(css[index : close+1])
		} else {
			out.WriteString("none")
			acc.add("external-images", "high", "CSS 外部资源已移除", "样式中的外部 url() 已替换为 none")
		}
		searchFrom = close + 1
	}
	return out.String()
}

func sanitizeCSSURLs(acc *checkAccumulator, value, elementName string) (string, bool) {
	original := value
	lower := strings.ToLower(value)
	if strings.Contains(lower, "expression(") || strings.Contains(lower, "javascript:") {
		acc.add("scripts", "high", "危险 CSS 值已移除", fmt.Sprintf("<%s> 的 URL 属性包含可执行内容", elementName))
		return "none", true
	}
	clean := stripExternalCSSURLs(acc, value)
	return clean, original != clean
}

func indexFold(haystack, needle string) int {
	return strings.Index(strings.ToLower(haystack), strings.ToLower(needle))
}

func ruleEnd(css string, start int) int {
	quote := byte(0)
	parenDepth := 0
	for index := start; index < len(css); index++ {
		char := css[index]
		if quote != 0 {
			if char == '\\' {
				index++
				continue
			}
			if char == quote {
				quote = 0
			}
			continue
		}
		switch char {
		case '\'', '"':
			quote = char
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ';':
			if parenDepth == 0 {
				return index + 1
			}
		}
	}
	return len(css)
}

func balancedBraceEnd(css string, open int) int {
	quote := byte(0)
	depth := 0
	for index := open; index < len(css); index++ {
		char := css[index]
		if quote != 0 {
			if char == '\\' {
				index++
				continue
			}
			if char == quote {
				quote = 0
			}
			continue
		}
		switch char {
		case '\'', '"':
			quote = char
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return index + 1
			}
		}
	}
	return len(css)
}

func urlParenEnd(css string, start int) int {
	quote := byte(0)
	depth := 1
	for index := start; index < len(css); index++ {
		char := css[index]
		if quote != 0 {
			if char == '\\' {
				index++
				continue
			}
			if char == quote {
				quote = 0
			}
			continue
		}
		switch char {
		case '\'', '"':
			quote = char
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

func parseViewport(attrs []xml.Attr) Viewport {
	viewport := Viewport{Width: 512, Height: 512, AspectRatio: 1}
	var width, height float64
	var viewBox string
	for _, attr := range attrs {
		switch strings.ToLower(attr.Name.Local) {
		case "viewbox":
			viewBox = strings.TrimSpace(attr.Value)
		case "width":
			width = parseDimension(attr.Value)
		case "height":
			height = parseDimension(attr.Value)
		}
	}
	if viewBox != "" {
		fields := strings.Fields(strings.ReplaceAll(viewBox, ",", " "))
		if len(fields) == 4 {
			w, wErr := strconv.ParseFloat(fields[2], 64)
			h, hErr := strconv.ParseFloat(fields[3], 64)
			if wErr == nil && hErr == nil && w > 0 && h > 0 && finitePositive(w) && finitePositive(h) {
				width, height = w, h
			}
		}
	}
	if width <= 0 || !finitePositive(width) {
		width = 512
	}
	if height <= 0 || !finitePositive(height) {
		height = 512
	}
	viewport.Width = width
	viewport.Height = height
	viewport.AspectRatio = width / height
	viewport.ViewBox = viewBox
	return viewport
}

func parseDimension(value string) float64 {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "" || strings.HasSuffix(lower, "%") {
		return 0
	}
	for _, suffix := range []string{"px", "pt", "pc", "cm", "mm", "in", "em", "ex"} {
		if strings.HasSuffix(lower, suffix) {
			lower = strings.TrimSpace(strings.TrimSuffix(lower, suffix))
			break
		}
	}
	number, err := strconv.ParseFloat(lower, 64)
	if err != nil {
		return 0
	}
	return number
}

func finitePositive(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0
}
