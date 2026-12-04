package policy

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Conflict 是一条定位到具体嵌入编号的策略冲突。
type Conflict struct {
	EmbedID   string `json:"embedId"`
	EmbedCode string `json:"embedCode"` // 展示用编号，与 EmbedID 一致
	Kind      Kind   `json:"kind"`
	Field     string `json:"field"`   // sources | permissions | iframeEnabled | batch | import
	Code      string `json:"code"`    // 稳定冲突码
	Message   string `json:"message"` // 中文描述，必须包含嵌入编号
}

// 稳定冲突码。
const (
	CodeBadSource         = "BAD_SOURCE"          // 来源条目非法（含危险协议）
	CodeSourceNotAllowed  = "SOURCE_NOT_ALLOWED"  // 实际来源不在允许列表
	CodeUnknownPermission = "UNKNOWN_PERMISSION"  // 声明了不存在的权限键
	CodePermNotApplicable = "PERM_NOT_APPLICABLE" // 权限不适用于该嵌入类型
	CodeIframeSwitchOff   = "IFRAME_SWITCH_OFF"   // 文档关闭 iframe 但嵌入仍申请执行
	CodeDuplicatePolicy   = "DUPLICATE_POLICY"    // 同批动作对同一嵌入给出矛盾声明
	CodeEmbedNotFound     = "EMBED_NOT_FOUND"     // 操作目标编号不存在
	CodeInvalidImport     = "INVALID_IMPORT"      // 导入文档结构非法
)

var bareDomainRe = regexp.MustCompile(`^(?i:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)(?:\.(?i:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?))*\.?[a-z]{2,}$|^localhost$`)

// SourceRule 是一条解析后的允许来源规则。
type SourceRule struct {
	Raw   string `json:"raw"`
	Kind  string `json:"kind"` // origin | domain | wildcard | inline
	Value string `json:"value"`
	Valid bool   `json:"valid"`
}

// ParseSource 把用户填写的来源条目解析为匹配规则。
// 明确拒绝 javascript:/data:/vbscript:/file: 等危险协议。
func ParseSource(raw string) SourceRule {
	s := strings.TrimSpace(raw)
	if s == "" {
		return SourceRule{Raw: raw, Valid: false}
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "inline:") {
		return SourceRule{Raw: s, Kind: "inline", Value: "inline:", Valid: true}
	}
	for _, bad := range []string{"javascript:", "data:", "vbscript:", "file:", "about:", "blob:"} {
		if strings.HasPrefix(lower, bad) {
			return SourceRule{Raw: s, Valid: false}
		}
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return SourceRule{Raw: s, Valid: false}
		}
		return SourceRule{
			Raw: s, Kind: "origin",
			Value: strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), Valid: true,
		}
	}
	host := s
	if strings.HasPrefix(host, "*.") {
		suffix := strings.TrimPrefix(host, "*.")
		// 通配后缀必须是一个具体域名（至少含一个点），拒绝 *.com 这类过宽规则。
		if suffix == "" || !strings.Contains(suffix, ".") || strings.ContainsAny(suffix, "/?#@:") || !bareDomainRe.MatchString(suffix) {
			return SourceRule{Raw: s, Valid: false}
		}
		return SourceRule{Raw: s, Kind: "wildcard", Value: strings.ToLower(suffix), Valid: true}
	}
	if strings.ContainsAny(host, "/?#@:") || !bareDomainRe.MatchString(host) {
		return SourceRule{Raw: s, Valid: false}
	}
	return SourceRule{Raw: s, Kind: "domain", Value: strings.ToLower(host), Valid: true}
}

// Matches 判断规则是否匹配嵌入的实际来源 origin。
func (r SourceRule) Matches(origin string) bool {
	if !r.Valid {
		return false
	}
	origin = strings.TrimSpace(origin)
	if r.Kind == "inline" {
		return strings.HasPrefix(strings.ToLower(origin), "inline:")
	}
	if strings.HasPrefix(strings.ToLower(origin), "inline:") {
		return false
	}
	u, err := url.Parse(origin)
	var host, scheme string
	if err == nil && u.Host != "" {
		host = strings.ToLower(u.Hostname())
		scheme = strings.ToLower(u.Scheme)
	} else {
		host = strings.ToLower(origin)
	}
	switch r.Kind {
	case "origin":
		return r.Value == strings.ToLower(scheme)+"://"+host || r.Value == host
	case "domain":
		return host == r.Value || strings.HasSuffix(host, "."+r.Value)
	case "wildcard":
		return strings.HasSuffix(host, "."+r.Value) && host != r.Value
	}
	return false
}

// SourcesAllow 判断实际来源是否命中任一允许规则。空列表只允许 inline。
func SourcesAllow(rules []string, origin string) bool {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(origin)), "inline:") {
		return true
	}
	for _, raw := range rules {
		if ParseSource(raw).Matches(origin) {
			return true
		}
	}
	return false
}

// conflictf 构造一条必含嵌入编号的冲突。
func conflictf(e Embed, field, code, format string, args ...any) Conflict {
	msg := "[" + e.ID + "] " + fmt.Sprintf(format, args...)
	return Conflict{EmbedID: e.ID, EmbedCode: e.ID, Kind: e.Kind, Field: field, Code: code, Message: msg}
}
