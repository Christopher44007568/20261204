package html2md

import (
	"encoding/json"
	"strings"
	"testing"
)

func assertContains(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("输出缺少 %q\n--- Markdown ---\n%s", want, got)
	}
}

func assertNotContains(t *testing.T, got, want string) {
	t.Helper()
	if strings.Contains(got, want) {
		t.Fatalf("输出不应包含 %q\n--- Markdown ---\n%s", want, got)
	}
}

func TestConvertFullPipelineMappings(t *testing.T) {
	r := Convert(fullFixture)
	md := r.Markdown

	// 标题映射
	assertContains(t, md, "# 标题 H1")
	assertContains(t, md, "## 副标题 *斜体*")

	// 行内强调、链接、行内代码
	assertContains(t, md, "**加粗**")
	assertContains(t, md, "[普通链接](https://example.com/p)")
	assertContains(t, md, "`inline code`")

	// 危险协议链接：保留文本、移除链接外壳，Markdown 中不得出现 javascript:
	assertContains(t, md, "危险链接文本保留")
	assertNotContains(t, md, "javascript:")

	// 列表：无序嵌套与有序 start
	assertContains(t, md, "- 第一项")
	assertContains(t, md, "- 第二项\n  - 嵌套项")
	assertContains(t, md, "3. 第三")
	assertContains(t, md, "4. 第四")

	// 表格：GFM 表头/分隔行/数据行，代码中的管道保持字面量
	assertContains(t, md, "| 姓名 | 分数 |")
	assertContains(t, md, "| --- | --- |")
	assertContains(t, md, "| 张三 | 90 |")
	assertContains(t, md, "| 李四 | `x|y` |")

	// 代码块：语言标记、实体只解码一次、内部 HTML/链接文本不被映射
	assertContains(t, md, "```go\npackage main")
	assertContains(t, md, `s := "a & b <c>"`)
	assertContains(t, md, `// <a href="x">not a link</a>`)
	assertNotContains(t, md, "[not a link]")

	// 引用与分隔线、图片
	assertContains(t, md, "> 引用一行")
	assertContains(t, md, "\n---\n")
	assertContains(t, md, "![Logo](/logo.png)")

	// 事件属性不得进入输出
	assertNotContains(t, md, "onclick")
	assertNotContains(t, md, "steal()")

	// 计数
	if r.Stats.Headings != 2 {
		t.Errorf("Headings = %d, want 2", r.Stats.Headings)
	}
	if r.Stats.Tables != 1 {
		t.Errorf("Tables = %d, want 1", r.Stats.Tables)
	}
	if r.Stats.CodeBlocks != 1 {
		t.Errorf("CodeBlocks = %d, want 1", r.Stats.CodeBlocks)
	}
	if r.Stats.Links != 1 {
		t.Errorf("Links = %d, want 1 (仅安全普通链接)", r.Stats.Links)
	}
	if r.Stats.Images != 1 {
		t.Errorf("Images = %d, want 1", r.Stats.Images)
	}
	if r.Stats.Lists != 3 {
		t.Errorf("Lists = %d, want 3 (ul + nested ul + ol)", r.Stats.Lists)
	}
	if r.Fingerprint == "" || !strings.HasPrefix(r.Fingerprint, "sha256:") {
		t.Errorf("fingerprint 异常: %q", r.Fingerprint)
	}
}

func TestConvertDroppedNodesHaveReasons(t *testing.T) {
	r := Convert(fullFixture)
	wantCodes := map[string]bool{
		"dangerous-script":            false,
		"dangerous-head-meta":         false,
		"non-content-style":           false,
		"unsafe-url-scheme":           false,
		"invisible-display-none":      false,
		"tracking-pixel-size":         false,
		"invisible-visibility-hidden": false,
		"dangerous-frame":             false,
	}
	for _, d := range r.Dropped {
		if d.ReasonCode == "" || d.Reason == "" || d.Tag == "" || d.Path == "" {
			t.Errorf("丢弃记录字段不完整: %+v", d)
		}
		if d.ID == "" || d.Kind != "node" {
			t.Errorf("丢弃记录 ID/Kind 异常: %+v", d)
		}
		if _, ok := wantCodes[d.ReasonCode]; ok {
			wantCodes[d.ReasonCode] = true
		}
	}
	for code, seen := range wantCodes {
		if !seen {
			t.Errorf("缺少预期丢弃原因码: %s", code)
		}
	}
	if r.Stats.DroppedNodes != len(r.Dropped) {
		t.Errorf("Stats.DroppedNodes=%d 与记录数 %d 不一致", r.Stats.DroppedNodes, len(r.Dropped))
	}
	// 事件属性净化记录
	foundHandler := false
	for _, s := range r.Sanitizations {
		if s.ReasonCode == "removed-event-handler" && s.Attribute == "onclick" {
			foundHandler = true
		}
		if s.Reason == "" || s.ID == "" {
			t.Errorf("净化记录字段不完整: %+v", s)
		}
	}
	if !foundHandler {
		t.Error("缺少 onclick 事件属性净化记录")
	}

	// 契约结构可序列化且原因不丢失
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("json.Marshal 失败: %v", err)
	}
	var back Result
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("json.Unmarshal 失败: %v", err)
	}
	if len(back.Dropped) != len(r.Dropped) {
		t.Errorf("JSON 往返后丢弃记录数丢失: %d -> %d", len(r.Dropped), len(back.Dropped))
	}
}

func TestConvertLinkAndCodeSemanticsSeparate(t *testing.T) {
	r := Convert(codeLinkFixture)
	md := r.Markdown
	// 链接文本里的代码仍是行内代码
	assertContains(t, md, "[`fn()`](https://e.com)")
	// 代码块内的链接/加粗语法必须保持字面量
	assertContains(t, md, "[not a link](https://x.example) and **not bold** & co")
	if r.Stats.Links != 1 {
		t.Errorf("Links = %d, want 1（仅 <a> 链接；代码块内文本不算）", r.Stats.Links)
	}
	if r.Stats.CodeBlocks != 1 {
		t.Errorf("CodeBlocks = %d, want 1", r.Stats.CodeBlocks)
	}
	// 含反引号的行内代码使用更长的反引号围栏
	assertContains(t, md, "`` a`b ``")
}

func TestConvertEmptyAndFragment(t *testing.T) {
	r := Convert("")
	if r.Markdown != "" {
		t.Errorf("空输入应产出空 Markdown，得到 %q", r.Markdown)
	}
	if r.Dropped == nil || r.Sanitizations == nil {
		t.Error("空结果的 Dropped/Sanitizations 应为非 nil 切片")
	}
	frag := Convert("<section><h2>片段</h2><p>正文</p></section>")
	assertContains(t, frag.Markdown, "## 片段")
	assertContains(t, frag.Markdown, "正文")
}
