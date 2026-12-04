package api

import (
	"encoding/json"
	"regexp"
	"strings"
)

var (
	scriptTagPattern     = regexp.MustCompile(`(?is)<\s*script[^>]*>.*?<\s*/\s*script\s*>`)
	anyTagPattern        = regexp.MustCompile(`(?is)<[^>]*>`)
	eventAttrPattern     = regexp.MustCompile(`(?is)\son[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	javascriptURIPattern = regexp.MustCompile(`(?i)javascript\s*:`)
)

// stripExecutableHTML 移除摘录文本中可能携带的可执行 HTML：
// 先完整移除 <script> 块，再剥掉其余标签与事件属性、javascript: 协议。
// 即使来源页面被篡改，导出结果也只保留纯文本。
func stripExecutableHTML(input string) string {
	out := scriptTagPattern.ReplaceAllString(input, "")
	out = anyTagPattern.ReplaceAllString(out, "")
	out = eventAttrPattern.ReplaceAllString(out, "")
	out = javascriptURIPattern.ReplaceAllString(out, "")
	return strings.TrimSpace(out)
}

// safePlain 用于 text/plain 导出：去脚本、去标签，并把残留尖括号
// 替换为全角符号，保证输出不含任何 HTML 标签形态。
func safePlain(input string) string {
	out := stripExecutableHTML(input)
	out = strings.ReplaceAll(out, "<", "＜")
	out = strings.ReplaceAll(out, ">", "＞")
	return out
}

// safeJSONString 用于 JSON 导出：剥离可执行 HTML 与所有标签，
// 再把残留的裸尖括号与 & 显式转义，保证导出字节中不存在任何
// 可被浏览器当作标签解析的形态（防御性处理，即使标签正则漏匹配）。
func safeJSONString(input string) string {
	out := stripExecutableHTML(input)
	out = strings.ReplaceAll(out, "<", `\u003c`)
	out = strings.ReplaceAll(out, ">", `\u003e`)
	out = strings.ReplaceAll(out, "&", `\u0026`)
	return out
}

// safeText 是已净化的字符串。其 MarshalJSON 直接输出安全转义后的字节，
// 跳过默认编码器的二次转义（避免 \u003c 变成 \\u003c）。
type safeText string

func (s safeText) MarshalJSON() ([]byte, error) {
	cleaned := stripExecutableHTML(string(s))
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return nil, err
	}
	out := strings.ReplaceAll(string(raw), `<`, `\u003c`)
	out = strings.ReplaceAll(out, `>`, `\u003e`)
	out = strings.ReplaceAll(out, `&`, `\u0026`)
	return []byte(out), nil
}

var _ json.Marshaler = safeText("")
