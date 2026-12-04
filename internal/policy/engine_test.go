package policy

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSeedCoversFourKindsWithUniqueCodes(t *testing.T) {
	doc := SeedDocument()
	seen := map[string]bool{}
	kinds := map[Kind]bool{}
	for _, e := range doc.Embeds {
		if e.ID == "" || seen[e.ID] {
			t.Fatalf("嵌入编号为空或重复: %+v", e)
		}
		seen[e.ID] = true
		kinds[e.Kind] = true
		if e.Declaration.Permissions == nil {
			t.Fatalf("%s 缺少权限声明", e.ID)
		}
	}
	for _, k := range []Kind{KindVideo, KindCode, KindChart, KindIframe} {
		if !kinds[k] {
			t.Fatalf("种子文档缺少嵌入类型 %s", k)
		}
	}
	if len(doc.Embeds) < 4 {
		t.Fatalf("至少需要四类各一个嵌入，实际 %d", len(doc.Embeds))
	}
}

func TestSourceMatchingAndDangerousSchemes(t *testing.T) {
	cases := []struct {
		rule   string
		origin string
		want   bool
	}{
		{"https://cdn.example.com", "https://cdn.example.com", true},
		{"cdn.example.com", "https://cdn.example.com", true},
		{"example.com", "https://a.b.example.com", true},
		{"*.example.com", "https://api.example.com", true},
		{"*.example.com", "https://example.com", false},
		{"https://stats.example.com", "https://stats.thirdparty.example.org", false},
		{"inline:", "inline:", true},
	}
	for _, c := range cases {
		r := ParseSource(c.rule)
		if !r.Valid {
			t.Fatalf("规则 %q 应合法", c.rule)
		}
		if got := r.Matches(c.origin); got != c.want {
			t.Errorf("规则 %q 匹配 %q = %v, want %v", c.rule, c.origin, got, c.want)
		}
	}
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,x", "vbscript:x", "http://", "*.com"} {
		if r := ParseSource(bad); r.Valid {
			t.Errorf("危险/非法来源 %q 不应通过解析", bad)
		}
	}
}

func TestSeedConflictLocatesEMB005(t *testing.T) {
	rep := AnalyzeDocument(SeedDocument())
	var found *Conflict
	for i := range rep.Conflicts {
		c := rep.Conflicts[i]
		if c.EmbedID == "EMB-005" && c.Code == CodeSourceNotAllowed {
			found = &c
		}
	}
	if found == nil {
		t.Fatalf("应存在定位到 EMB-005 的 SOURCE_NOT_ALLOWED 冲突，实际: %+v", rep.Conflicts)
	}
	if !strings.Contains(found.Message, "EMB-005") {
		t.Fatalf("冲突消息必须包含具体嵌入编号，实际: %q", found.Message)
	}
	if rep.Decisions["EMB-005"].Active {
		t.Fatal("来源冲突的 EMB-005 必须为静态占位")
	}
	for _, id := range []string{"EMB-001", "EMB-002", "EMB-003", "EMB-004"} {
		if !rep.Decisions[id].Active {
			t.Errorf("种子中 %s 初始应执行中，原因: %v", id, rep.Decisions[id].Reasons)
		}
	}
}

func TestSaveDeclarationOnlyAffectsTargetAndTwoPhase(t *testing.T) {
	doc := SeedDocument()
	before := doc.Clone()

	// 1) 关闭 EMB-004 的执行权限：应产生 active -> placeholder 两阶段计划。
	orig4 := doc.Embeds[3].Declaration
	off := Declaration{
		Sources:      append([]string(nil), orig4.Sources...),
		Permissions:  map[string]bool{},
		FallbackText: orig4.FallbackText,
	}
	for k, v := range orig4.Permissions {
		off.Permissions[k] = v
	}
	off.Permissions[PermExecute] = false
	req := OperationRequest{ActionID: "act-save-004", Action: "save-declaration",
		Document: &doc, EmbedID: "EMB-004", Declaration: &off}
	resp, err := Process(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "applied" {
		t.Fatalf("显式关闭权限不是冲突，status=%s conflicts=%+v", resp.Status, resp.Conflicts)
	}
	if len(resp.Transitions) != 1 || resp.Transitions[0].EmbedID != "EMB-004" {
		t.Fatalf("应只有 EMB-004 产生过渡，实际 %+v", resp.Transitions)
	}
	tr := resp.Transitions[0]
	if tr.From != "active" || tr.To != "placeholder" || len(tr.Steps) != 2 {
		t.Fatalf("过渡应为 active->placeholder 两阶段，实际 %+v", tr)
	}
	if tr.Steps[0].Phase != "freeze" || tr.Steps[0].DelayMs <= 0 || tr.Steps[1].Phase != "placeholder" {
		t.Fatalf("必须先 freeze（带停留）再 placeholder，实际 %+v", tr.Steps)
	}
	item := resp.Results[0]
	if item.Decision.Active || len(item.Decision.Reasons) == 0 {
		t.Fatalf("EMB-004 决策应为降级并给出原因: %+v", item.Decision)
	}
	if !strings.Contains(item.Decision.FallbackText, "协作看板") {
		t.Fatalf("降级文本应使用该嵌入独立保存的文案: %q", item.Decision.FallbackText)
	}

	// 2) 其它嵌入声明必须原样不变（只影响相关嵌入）。
	next := resp.Document
	for _, id := range []string{"EMB-001", "EMB-002", "EMB-003", "EMB-005"} {
		oldE, _ := before.FindEmbed(id)
		newE, _ := next.FindEmbed(id)
		if !declEqual(oldE.Declaration, newE.Declaration) {
			t.Errorf("修改 EMB-004 不应改变 %s 的独立声明", id)
		}
	}
	if next.Embeds[3].Declaration.Permissions[PermExecute] != false {
		t.Fatal("EMB-004 的执行权限应已独立保存为 false")
	}
}

func TestFixConflictSourceRestoresActive(t *testing.T) {
	doc := SeedDocument()
	fixed := doc.Embeds[4].Declaration
	fixed.Sources = []string{"https://stats.thirdparty.example.org"}
	req := OperationRequest{ActionID: "act-fix-005", Action: "save-declaration",
		Document: &doc, EmbedID: "EMB-005", Declaration: &fixed}
	resp, err := Process(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "applied" {
		t.Fatalf("修正来源后应 applied，status=%s conflicts=%+v", resp.Status, resp.Conflicts)
	}
	d := resp.Report.Decisions["EMB-005"]
	if !d.Active {
		t.Fatalf("来源修正后 EMB-005 应恢复执行: %v", d.Reasons)
	}
	if len(resp.Transitions) != 1 || resp.Transitions[0].To != "active" {
		t.Fatalf("应产生 placeholder->active 恢复过渡: %+v", resp.Transitions)
	}
}

func TestIframeSwitchOffDegradesIframesOnly(t *testing.T) {
	doc := SeedDocument()
	off := false
	req := OperationRequest{ActionID: "act-switch-off", Action: "set-iframe-switch",
		Document: &doc, IframeEnabled: &off}
	resp, err := Process(req)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Document.IframeEnabled == false {
		t.Fatal("开关应已写入文档")
	}
	// EMB-004 原本 active，应产生静止->占位过渡；EMB-005 本就占位，无翻转过渡。
	var got004 *Transition
	for i := range resp.Transitions {
		if resp.Transitions[i].EmbedID == "EMB-004" {
			got004 = &resp.Transitions[i]
		}
		if resp.Transitions[i].EmbedID == "EMB-001" {
			t.Fatal("视频嵌入不应受文档 iframe 开关影响")
		}
	}
	if got004 == nil || got004.To != "placeholder" || got004.Steps[0].Phase != "freeze" {
		t.Fatalf("关闭 iframe 后 EMB-004 应先静止再占位: %+v", resp.Transitions)
	}
	rep := resp.Report
	if rep.Decisions["EMB-004"].Active {
		t.Fatal("开关关闭后 EMB-004 必须非活动")
	}
	for _, id := range []string{"EMB-001", "EMB-002", "EMB-003"} {
		if !rep.Decisions[id].Active {
			t.Errorf("非 iframe 嵌入 %s 不应被 iframe 开关影响: %v", id, rep.Decisions[id].Reasons)
		}
	}
}

func TestBatchDuplicatePolicyLocatesEmbedAndSkipsGroup(t *testing.T) {
	doc := SeedDocument()
	good := doc.Embeds[0].Declaration
	dup1 := Declaration{Sources: []string{}, Permissions: map[string]bool{PermExecute: true}, FallbackText: "d1"}
	dup2 := Declaration{Sources: []string{}, Permissions: map[string]bool{PermExecute: false}, FallbackText: "d2"}
	req := OperationRequest{ActionID: "act-batch-dup", Action: "apply-batch", Document: &doc, Items: []PolicyItem{
		{EmbedID: "EMB-001", Declaration: good},
		{EmbedID: "EMB-002", Declaration: dup1},
		{EmbedID: "EMB-002", Declaration: dup2},
	}}
	resp, err := Process(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "conflict" {
		t.Fatalf("重复声明应使整体状态为 conflict，got %s", resp.Status)
	}
	var dup *Conflict
	for i := range resp.Conflicts {
		if resp.Conflicts[i].Code == CodeDuplicatePolicy {
			dup = &resp.Conflicts[i]
		}
	}
	if dup == nil || dup.EmbedID != "EMB-002" || !strings.Contains(dup.Message, "EMB-002") {
		t.Fatalf("重复策略冲突必须定位 EMB-002: %+v", resp.Conflicts)
	}
	// 重复编号整组不写入：EMB-002 保持种子声明（execute=true 本来就是 true…
	// 这里用来源区分：dup 声明未改来源，仍为 inline；关键是没有过渡）。
	for _, tr := range resp.Transitions {
		if tr.EmbedID == "EMB-002" {
			t.Fatalf("冲突组不应产生过渡副作用: %+v", tr)
		}
	}
	// EMB-001 正常应用且结果独立。
	var r1 *ItemResult
	for i := range resp.Results {
		if resp.Results[i].EmbedID == "EMB-001" {
			r1 = &resp.Results[i]
		}
	}
	if r1 == nil || r1.Status != "ok" {
		t.Fatalf("无冲突条目应独立成功: %+v", resp.Results)
	}
}

func TestImportDoesNotInheritHostPermissions(t *testing.T) {
	host := SeedDocument() // 宿主 iframe 开关=true，EMB-004 有执行权限
	sample := SampleImportDocument()
	raw, err := json.Marshal(sample)
	if err != nil {
		t.Fatal(err)
	}
	imported, isolation, conflicts, err := ImportDocument(raw, host)
	if err != nil {
		t.Fatal(err)
	}
	if isolation.InheritedHostPermissions {
		t.Fatal("导入文档不得继承宿主权限")
	}
	if isolation.HostIframeEnabled != true || isolation.ImportedIframeEnabled != false {
		t.Fatalf("隔离报告开关对比错误: %+v", isolation)
	}
	hostIDs := map[string]bool{}
	for _, id := range isolation.HostEmbedIDs {
		hostIDs[id] = true
	}
	for _, e := range imported.Embeds {
		if hostIDs[e.ID] {
			t.Fatalf("导入文档混入宿主嵌入编号 %s", e.ID)
		}
		if !e.DeclarationIndependent() {
			t.Fatalf("导入嵌入 %s 声明不完整", e.ID)
		}
	}
	rep := AnalyzeDocument(imported)
	if rep.Decisions["EMB-203"].Active {
		t.Fatal("导入文档自带 iframeEnabled=false，EMB-203 必须静态占位")
	}
	if rep.Decisions["EMB-202"].Active {
		t.Fatal("导入样例 EMB-202 自带 execute=false，必须静态展示代码")
	}
	if !rep.Decisions["EMB-201"].Active {
		t.Fatalf("EMB-201 自带匹配来源与播放权限应执行: %v", rep.Decisions["EMB-201"].Reasons)
	}
	_ = conflicts
}

func TestImportRejectsBadJSONAndEmptyEmbeds(t *testing.T) {
	host := SeedDocument()
	if _, _, _, err := ImportDocument([]byte("{not json"), host); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	if _, _, _, err := ImportDocument([]byte(`{"title":"x","embeds":[]}`), host); err == nil {
		t.Fatal("空 embeds 应报错")
	}
}

func TestProcessRejectsMissingActionIDAndUnknownAction(t *testing.T) {
	if _, err := Process(OperationRequest{Action: "validate"}); err == nil {
		t.Fatal("缺少 actionId 应拒绝")
	}
	doc := SeedDocument()
	if _, err := Process(OperationRequest{ActionID: "a1", Action: "nope", Document: &doc}); err == nil {
		t.Fatal("未知动作应拒绝")
	}
}

func declEqual(a, b Declaration) bool {
	if a.FallbackText != b.FallbackText {
		return false
	}
	if len(a.Sources) != len(b.Sources) {
		return false
	}
	for i := range a.Sources {
		if a.Sources[i] != b.Sources[i] {
			return false
		}
	}
	if len(a.Permissions) != len(b.Permissions) {
		return false
	}
	for k, v := range a.Permissions {
		if b.Permissions[k] != v {
			return false
		}
	}
	return true
}

// DeclarationIndependent 辅助测试：导入的每条声明都显式携带权限映射。
func (d Embed) DeclarationIndependent() bool {
	return d.Declaration.Permissions != nil && d.Declaration.Sources != nil
}
