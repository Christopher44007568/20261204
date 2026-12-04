package policy

import (
	"fmt"
	"strings"
)

// Decision 是单个嵌入在当前策略下的生效结论。
type Decision struct {
	EmbedID       string          `json:"embedId"`
	EmbedCode     string          `json:"embedCode"`
	Kind          Kind            `json:"kind"`
	Active        bool            `json:"active"` // true=可保持真实实例；false=必须静态占位
	Phase         string          `json:"phase"`  // active | placeholder
	Reasons       []string        `json:"reasons"`
	Permissions   map[string]bool `json:"permissions"`
	AllowedSource []string        `json:"allowedSources"`
	FallbackText  string          `json:"fallbackText"`
}

// PhaseStep 描述两阶段降级中的一个步骤。
type PhaseStep struct {
	Phase   string `json:"phase"` // freeze | placeholder | activate
	Label   string `json:"label"`
	DelayMs int    `json:"delayMs"` // 进入该阶段后停留的毫秒数
	Action  string `json:"action"`  // teardown | render-placeholder | render-active
}

// Transition 是某个嵌入实例的运行时过渡计划。
type Transition struct {
	EmbedID string      `json:"embedId"`
	From    string      `json:"from"` // active | placeholder
	To      string      `json:"to"`
	Trigger string      `json:"trigger"`
	Steps   []PhaseStep `json:"steps"`
}

// Report 是整份文档的策略分析结果。
type Report struct {
	Conflicts  []Conflict            `json:"conflicts"`
	Decisions  map[string]Decision   `json:"decisions"`
	ConflictBy map[string][]Conflict `json:"conflictByEmbed"`
}

// AnalyzeDocument 计算每个嵌入的生效决策与全部冲突。
func AnalyzeDocument(doc Document) Report {
	rep := Report{
		Conflicts:  []Conflict{},
		Decisions:  map[string]Decision{},
		ConflictBy: map[string][]Conflict{},
	}
	for _, e := range doc.Embeds {
		cs := validateEmbed(doc, e)
		rep.Conflicts = append(rep.Conflicts, cs...)
		if len(cs) > 0 {
			rep.ConflictBy[e.ID] = cs
		}
		rep.Decisions[e.ID] = decide(doc, e)
	}
	return rep
}

// validateEmbed 产生定位到 e.ID 的全部策略冲突。
func validateEmbed(doc Document, e Embed) []Conflict {
	var cs []Conflict
	decl := e.Declaration

	// 1. 来源条目合法性（拒绝危险协议）。
	for _, raw := range decl.Sources {
		rule := ParseSource(raw)
		if !rule.Valid {
			cs = append(cs, conflictf(e, "sources", CodeBadSource,
				"允许来源条目 %q 非法：仅支持 http/https origin、域名或 *.域名 通配，禁止 javascript:/data: 等协议", raw))
		}
	}

	// 2. 实际来源必须命中允许列表。
	origin := strings.TrimSpace(e.Origin)
	if origin == "" {
		origin = "inline:"
	}
	if !strings.HasPrefix(strings.ToLower(origin), "inline:") && !SourcesAllow(decl.Sources, origin) {
		cs = append(cs, conflictf(e, "sources", CodeSourceNotAllowed,
			"实际来源 %s 不在允许来源 %v 中，策略与嵌入声明冲突", origin, decl.Sources))
	}

	// 3. 权限键必须存在且适用于该类型。
	known := map[string]bool{}
	for _, p := range Perms(e.Kind) {
		known[p.Key] = true
	}
	for key := range decl.Permissions {
		if !known[key] {
			cs = append(cs, conflictf(e, "permissions", CodeUnknownPermission,
				"声明了未知权限 %q（%s 支持的权限：%s）", key, KindLabel(e.Kind), permKeyList(e.Kind)))
			continue
		}
		if !permApplies(e.Kind, key) {
			cs = append(cs, conflictf(e, "permissions", CodePermNotApplicable,
				"权限 %q（%s）不适用于 %s 嵌入", key, PermLabel(e.Kind, key), KindLabel(e.Kind)))
		}
	}

	// 4. 文档级 iframe 总开关与 iframe 嵌入的执行授权相互矛盾。
	if e.Kind == KindIframe && !doc.IframeEnabled && decl.Permissions[PermExecute] {
		cs = append(cs, conflictf(e, "iframeEnabled", CodeIframeSwitchOff,
			"文档已关闭 iframe 总开关，但该嵌入声明仍授予“执行嵌入脚本”权限，两层策略冲突"))
	}
	return cs
}

func permApplies(k Kind, key string) bool {
	for _, p := range Perms(k) {
		if p.Key == key {
			return true
		}
	}
	return false
}

func permKeyList(k Kind) string {
	keys := make([]string, 0, len(permCatalog[k]))
	for _, p := range permCatalog[k] {
		keys = append(keys, p.Key)
	}
	return strings.Join(keys, "、")
}

// decide 给出单个嵌入的最终生效状态（安全默认：任何不满足都降级占位）。
func decide(doc Document, e Embed) Decision {
	decl := e.Declaration
	d := Decision{
		EmbedID:       e.ID,
		EmbedCode:     e.ID,
		Kind:          e.Kind,
		Permissions:   map[string]bool{},
		AllowedSource: append([]string(nil), decl.Sources...),
		FallbackText:  strings.TrimSpace(decl.FallbackText),
		Reasons:       []string{},
	}
	if d.FallbackText == "" {
		d.FallbackText = DefaultFallback(e.Kind)
	}
	for _, p := range Perms(e.Kind) {
		d.Permissions[p.Key] = decl.Permissions[p.Key]
	}

	origin := strings.TrimSpace(e.Origin)
	if origin == "" {
		origin = "inline:"
	}
	remote := !strings.HasPrefix(strings.ToLower(origin), "inline:")
	if remote {
		if !SourcesAllow(decl.Sources, origin) {
			d.Reasons = append(d.Reasons, fmt.Sprintf("来源 %s 未被允许", origin))
		}
		if !d.Permissions[PermNetwork] {
			d.Reasons = append(d.Reasons, "“加载来源”权限已关闭")
		}
	}
	activeKey := ActivePerm(e.Kind)
	if activeKey != "" && !d.Permissions[activeKey] {
		d.Reasons = append(d.Reasons, fmt.Sprintf("“%s”权限已关闭", PermLabel(e.Kind, activeKey)))
	}
	if e.Kind == KindIframe && !doc.IframeEnabled {
		d.Reasons = append(d.Reasons, "文档级 iframe 开关已关闭")
	}
	d.Active = len(d.Reasons) == 0
	if d.Active {
		d.Phase = "active"
	} else {
		d.Phase = "placeholder"
	}
	return d
}

// FreezeDelayMs 是“先静止”阶段的停留时长（与 UI 约定一致）。
const FreezeDelayMs = 550

// placeholderTransition 构造 active -> placeholder 的两阶段计划。
func placeholderTransition(id, trigger string) Transition {
	return Transition{
		EmbedID: id, From: "active", To: "placeholder", Trigger: trigger,
		Steps: []PhaseStep{
			{Phase: "freeze", Label: "实例已静止：停止执行、定时器与消息桥", DelayMs: FreezeDelayMs, Action: "teardown"},
			{Phase: "placeholder", Label: "替换为静态占位并展示降级文本", DelayMs: 0, Action: "render-placeholder"},
		},
	}
}

// activeTransition 构造 placeholder -> active 的恢复计划。
func activeTransition(id, trigger string) Transition {
	return Transition{
		EmbedID: id, From: "placeholder", To: "active", Trigger: trigger,
		Steps: []PhaseStep{
			{Phase: "activate", Label: "按新策略恢复真实嵌入实例", DelayMs: 0, Action: "render-active"},
		},
	}
}

// diffTransition 对比新旧决策，生成运行时过渡计划；无状态翻转返回 nil。
func diffTransition(id, trigger string, oldD, newD Decision) *Transition {
	if oldD.Active == newD.Active {
		return nil
	}
	if oldD.Active && !newD.Active {
		t := placeholderTransition(id, trigger)
		return &t
	}
	t := activeTransition(id, trigger)
	return &t
}
