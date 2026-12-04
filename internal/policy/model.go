// Package policy 实现“编辑内容嵌入策略中心”的核心规则：
// 每类嵌入（视频占位 / 代码片段 / 图表组件 / iframe）独立保存
// 允许来源、权限与降级文本，并负责冲突定位、生效决策、
// 两阶段（静止 -> 占位）过渡计划以及导入文档隔离。
package policy

import "strings"

// Kind 是受策略中心管理的嵌入类型。
type Kind string

const (
	KindVideo  Kind = "video"  // 视频占位
	KindCode   Kind = "code"   // 代码片段
	KindChart  Kind = "chart"  // 图表组件
	KindIframe Kind = "iframe" // iframe 嵌入
)

// 权限键在 JSON 与 UI 中保持稳定，不要随意改名。
const (
	PermNetwork    = "network"    // 加载远程来源资源
	PermExecute    = "execute"    // 执行脚本 / 运行代码（code、iframe）
	PermPlay       = "play"       // 允许播放（video）
	PermAutoplay   = "autoplay"   // 自动播放（video）
	PermFullscreen = "fullscreen" // 全屏（video、iframe）
	PermRender     = "render"     // 渲染图表（chart）
	PermDataFetch  = "data_fetch" // 图表拉取数据（chart）
	PermClipboard  = "clipboard"  // 剪贴板（iframe）
	PermPopup      = "popup"      // 弹窗（iframe）
)

// PermSpec 描述一个权限项及其中文标签。Execution=true 的权限属于
// “执行类”权限：关闭后已有实例必须先静止再替换为静态占位。
type PermSpec struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Execution bool   `json:"execution"`
}

// permCatalog 按嵌入类型声明可用权限（安全默认：缺失即 false）。
var permCatalog = map[Kind][]PermSpec{
	KindVideo: {
		{PermNetwork, "加载视频来源", false},
		{PermPlay, "允许播放", true},
		{PermAutoplay, "自动播放", false},
		{PermFullscreen, "全屏播放", false},
	},
	KindCode: {
		{PermNetwork, "加载外部依赖", false},
		{PermExecute, "运行代码", true},
	},
	KindChart: {
		{PermNetwork, "加载图表资源", false},
		{PermRender, "渲染图表", true},
		{PermDataFetch, "拉取图表数据", false},
	},
	KindIframe: {
		{PermNetwork, "加载嵌入来源", false},
		{PermExecute, "执行嵌入脚本", true},
		{PermFullscreen, "全屏", false},
		{PermClipboard, "剪贴板", false},
		{PermPopup, "弹窗", false},
	},
}

// KindLabel 返回嵌入类型的中文名称。
func KindLabel(k Kind) string {
	switch k {
	case KindVideo:
		return "视频占位"
	case KindCode:
		return "代码片段"
	case KindChart:
		return "图表组件"
	case KindIframe:
		return "iframe"
	default:
		return string(k)
	}
}

// Perms 返回某类嵌入的权限目录副本。
func Perms(k Kind) []PermSpec {
	src := permCatalog[k]
	out := make([]PermSpec, len(src))
	copy(out, src)
	return out
}

// ActivePerm 返回决定该类嵌入能否保持“执行中”的执行类权限键。
func ActivePerm(k Kind) string {
	for _, p := range permCatalog[k] {
		if p.Execution {
			return p.Key
		}
	}
	return ""
}

// PermLabel 返回权限的中文标签，未知键回退为键本身。
func PermLabel(k Kind, key string) string {
	for _, p := range permCatalog[k] {
		if p.Key == key {
			return p.Label
		}
	}
	return key
}

// DefaultFallback 返回各类型的默认降级文本。
func DefaultFallback(k Kind) string {
	switch k {
	case KindVideo:
		return "视频占位已降级：来源或播放权限未获允许，仅展示静态封面与说明。"
	case KindCode:
		return "代码片段已降级：运行权限未授予，仅展示静态代码文本。"
	case KindChart:
		return "图表组件已降级：渲染或数据权限未获允许，已显示静态摘要。"
	case KindIframe:
		return "iframe 嵌入已降级：文档开关、允许来源或执行权限不满足，已替换为静态占位。"
	default:
		return "该嵌入已按策略降级为静态占位。"
	}
}

// Declaration 是单个嵌入独立保存的策略声明。
type Declaration struct {
	// Sources 允许来源：完整 origin（https://a.example.com）、
	// 裸域名（example.com）或通配符（*.example.com），每项一条。
	Sources []string `json:"sources"`
	// Permissions 权限开关；未出现的键按 false 处理（安全默认）。
	Permissions map[string]bool `json:"permissions"`
	// FallbackText 被阻断时展示的降级文本；为空时使用类型默认文案。
	FallbackText string `json:"fallbackText"`
}

// Embed 是文档中的一个嵌入实例，编号 ID 是冲突定位的锚点。
type Embed struct {
	ID          string      `json:"id"`
	Kind        Kind        `json:"kind"`
	Title       string      `json:"title"`
	Origin      string      `json:"origin"`
	Src         string      `json:"src,omitempty"`
	Content     string      `json:"content,omitempty"`
	Declaration Declaration `json:"declaration"`
}

// Document 是一份可编辑、可导入的文档；IframeEnabled 是文档级 iframe 总开关。
type Document struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	IframeEnabled bool    `json:"iframeEnabled"`
	Embeds        []Embed `json:"embeds"`
	Imported      bool    `json:"imported,omitempty"`
	SourceLabel   string  `json:"sourceLabel,omitempty"`
	UpdatedAt     int64   `json:"updatedAt,omitempty"`
}

// Clone 返回文档的深拷贝，保证操作在请求作用域内计算、不污染输入。
func (d Document) Clone() Document {
	out := d
	out.Embeds = make([]Embed, len(d.Embeds))
	for i, e := range d.Embeds {
		e.Declaration.Sources = append([]string(nil), e.Declaration.Sources...)
		if e.Declaration.Permissions != nil {
			e.Declaration.Permissions = mapsClone(e.Declaration.Permissions)
		}
		out.Embeds[i] = e
	}
	return out
}

func mapsClone(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// FindEmbed 按编号查找嵌入。
func (d *Document) FindEmbed(id string) (*Embed, int) {
	for i := range d.Embeds {
		if d.Embeds[i].ID == id {
			return &d.Embeds[i], i
		}
	}
	return nil, -1
}

// Catalog 返回前端渲染表单所需的权限目录与类型标签。
func Catalog() map[string]any {
	kinds := []Kind{KindVideo, KindCode, KindChart, KindIframe}
	out := make(map[string]any, len(kinds))
	for _, k := range kinds {
		out[string(k)] = map[string]any{
			"label":       KindLabel(k),
			"permissions": Perms(k),
			"fallback":    DefaultFallback(k),
		}
	}
	return out
}

// SplitLines 把文本域内容拆成去空、去重后的来源条目。
func SplitLines(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
