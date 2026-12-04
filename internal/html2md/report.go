package html2md

// EngineID 是 Go 接口桩对外声明的引擎标识，结构字段保持稳定可预期。
const EngineID = "html2md-go-stub/1.0"

// DropRecord 描述一个被移除的节点或被净化的属性，每条都带原因。
type DropRecord struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`       // node | attribute
	Category   string `json:"category"`   // dangerous | tracking | invisible | non-content | sanitized
	ReasonCode string `json:"reasonCode"` // 稳定机器可读原因码
	Reason     string `json:"reason"`     // 中文原因说明
	Tag        string `json:"tag,omitempty"`
	Path       string `json:"path,omitempty"`
	Snippet    string `json:"snippet,omitempty"`
	Attribute  string `json:"attribute,omitempty"`
	Value      string `json:"value,omitempty"`
}

// Stats 是转换计数，供前端做语义一致性比对。
type Stats struct {
	InputBytes     int            `json:"inputBytes"`
	ElementsParsed int            `json:"elementsParsed"`
	DroppedNodes   int            `json:"droppedNodes"`
	SanitizedAttrs int            `json:"sanitizedAttrs"`
	ReasonCounts   map[string]int `json:"reasonCounts"`
	Headings       int            `json:"headings"`
	Lists          int            `json:"lists"`
	Tables         int            `json:"tables"`
	Links          int            `json:"links"`
	Images         int            `json:"images"`
	CodeBlocks     int            `json:"codeBlocks"`
	InlineCodes    int            `json:"inlineCodes"`
	MarkdownChars  int            `json:"markdownChars"`
}

// Result 是 /api/convert 的可预期响应结构。
type Result struct {
	OK            bool         `json:"ok"`
	Engine        string       `json:"engine"`
	Markdown      string       `json:"markdown"`
	Dropped       []DropRecord `json:"dropped"`
	Sanitizations []DropRecord `json:"sanitizations"`
	Stats         Stats        `json:"stats"`
	Warnings      []string     `json:"warnings"`
	Fingerprint   string       `json:"fingerprint"`
}

// Report 收集清洗阶段的处置记录。
type Report struct {
	Dropped       []DropRecord
	Sanitizations []DropRecord
	ReasonCounts  map[string]int
	nodeSeq       int
	attrSeq       int
	elements      int
}

func (r *Report) addNode(rec DropRecord) {
	r.nodeSeq++
	rec.ID = formatID("node", r.nodeSeq)
	rec.Kind = "node"
	if r.Dropped == nil {
		r.Dropped = []DropRecord{}
	}
	r.Dropped = append(r.Dropped, rec)
	r.bump(rec.ReasonCode)
}

func (r *Report) addAttr(rec DropRecord) {
	r.attrSeq++
	rec.ID = formatID("attr", r.attrSeq)
	rec.Kind = "attribute"
	if r.Sanitizations == nil {
		r.Sanitizations = []DropRecord{}
	}
	r.Sanitizations = append(r.Sanitizations, rec)
	r.bump(rec.ReasonCode)
}

func (r *Report) bump(code string) {
	if r.ReasonCounts == nil {
		r.ReasonCounts = map[string]int{}
	}
	r.ReasonCounts[code]++
}

func formatID(prefix string, seq int) string {
	const digits = "0123456789"
	s := ""
	for seq > 0 {
		s = string(digits[seq%10]) + s
		seq /= 10
	}
	for len(s) < 3 {
		s = "0" + s
	}
	return prefix + "-" + s
}
