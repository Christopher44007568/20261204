package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "templates", "newsletter.html"))
	if err != nil {
		t.Fatalf("读取测试模板失败: %v", err)
	}
	return b
}

func TestScanDetectsAllFiveCategories(t *testing.T) {
	html := loadFixture(t)
	report := Scan(html, DefaultRules())

	want := map[Category]bool{
		CategoryScript:       false,
		CategoryForm:         false,
		CategoryDangerousCSS: false,
		CategoryExternal:     false,
		CategoryTracking:     false,
	}
	for _, is := range report.Issues {
		want[is.Category] = true
		if is.Suggestion == "" || is.Action == "" {
			t.Fatalf("问题 #%d 缺少替换建议或处置动作", is.ID)
		}
	}
	for cat, found := range want {
		if !found {
			t.Errorf("未检测到类别 %s", cat)
		}
	}
}

func TestTrackingAndExternalMarkedSeparately(t *testing.T) {
	html := loadFixture(t)
	report := Scan(html, DefaultRules())

	if report.TrackingPixels == 0 {
		t.Fatal("应单独标记不可见跟踪内容")
	}
	if report.ExternalResources == 0 {
		t.Fatal("应单独标记外部资源")
	}
	for _, is := range report.Issues {
		if is.Category == CategoryTracking {
			if !strings.Contains(is.Title, "跟踪") {
				t.Errorf("跟踪问题标题不明确: %s", is.Title)
			}
		}
	}
	if report.TrackingPixels+report.ExternalResources !=
		report.Count(CategoryTracking)+report.Count(CategoryExternal) {
		t.Fatal("跟踪与外部资源计数不一致")
	}
}

func TestDangerousStylesDetected(t *testing.T) {
	html := []byte(`<div style="position:fixed; x:expression(1)">x</div>
<style>@import url(https://x.example/a.css);</style>`)
	report := Scan(html, DefaultRules())
	if report.Count(CategoryDangerousCSS) == 0 {
		t.Fatal("应检测到危险样式")
	}
}

func TestRuleConflictShowsAdoptedRule(t *testing.T) {
	html := []byte(`<img src="https://trusted-cdn.example.com/logo.png" alt="">`)
	report := Scan(html, DefaultRules())
	if len(report.Issues) != 1 {
		t.Fatalf("期望 1 个外部资源问题，实际 %d", len(report.Issues))
	}
	rr := report.Issues[0].Rules
	if rr == nil || len(rr.Considered) < 2 {
		t.Fatalf("应记录规则冲突，实际 %+v", rr)
	}
	if rr.Effective != DecisionDeny || rr.Applied != "deny-external" {
		t.Fatalf("冲突最终应采用 deny-external，实际 %s/%s", rr.Effective, rr.Applied)
	}
}

func TestLocalSchemesNotExternal(t *testing.T) {
	html := []byte(`<a href="about:blank">a</a><img src="cid:logo" alt="">
<a href="mailto:a@b.example">m</a>`)
	report := Scan(html, DefaultRules())
	if report.ExternalResources != 0 {
		t.Fatalf("本地协议不应标记为外部资源，实际 %d", report.ExternalResources)
	}
}

func TestCleanTemplateHasNoIssues(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "templates", "clean.html"))
	if err != nil {
		t.Fatal(err)
	}
	report := Scan(b, DefaultRules())
	if report.Total != 0 {
		for _, is := range report.Issues {
			t.Logf("意外问题: %s", is.String())
		}
		t.Fatalf("干净模板应扫描为 0，实际 %d", report.Total)
	}
}

func TestRescanAfterFixMatchesPreviewAndInert(t *testing.T) {
	html := loadFixture(t)
	rules := DefaultRules()
	original := Scan(html, rules)

	preview := ApplyFixes(html, original, func(is Issue) bool { return true })
	previewReport := Scan(preview, rules)

	confirmed := ApplyFixes(html, original, func(is Issue) bool { return true })
	confirmedReport := Scan(confirmed, rules)

	if previewReport.Total != confirmedReport.Total {
		t.Fatalf("预览剩余 %d 与确认后剩余 %d 不一致",
			previewReport.Total, confirmedReport.Total)
	}
	if string(preview) != string(confirmed) {
		t.Fatal("预览与确认修复必须由同一管线生成相同结果")
	}

	// Retained form controls must remain present but non-executable.
	out := string(confirmed)
	if strings.Contains(out, "<form") || strings.Contains(out, "</form>") {
		t.Fatal("修复后不得残留 form 标签")
	}
	for _, bad := range []string{"type=\"submit\"", "type=\"image\"", "onclick", "javascript:"} {
		if strings.Contains(out, bad) {
			t.Errorf("修复后仍含可执行内容: %s", bad)
		}
	}
	if !strings.Contains(out, "disabled=\"disabled\"") {
		t.Fatal("保留的控件必须带 disabled，确认后仍不可执行")
	}
}

func TestFixProducesValidNonOverlappingMarkup(t *testing.T) {
	html := loadFixture(t)
	report := Scan(html, DefaultRules())
	fixed := ApplyFixes(html, report, func(is Issue) bool { return true })

	out := string(fixed)
	// Every surviving tag must be well-formed (opens with '<' + name).
	tagCount := 0
	for _, m := range tagRe.FindAllSubmatchIndex(fixed, -1) {
		tagCount++
		if fixed[m[0]] != '<' {
			t.Fatalf("修复产生了畸形标签: %q", string(fixed[m[0]:m[1]]))
		}
	}
	if tagCount == 0 {
		t.Fatal("修复结果应保留正常的静态标签")
	}
	// No external URL may survive a full fix.
	if externalURL.Match(fixed) {
		t.Errorf("修复后仍存在外部 URL:\n%s", out)
	}
}

func TestUserReplacementThenRescan(t *testing.T) {
	html := []byte(`<img src="https://track.example/pixel.gif" width="1" height="1" alt="">`)
	report := Scan(html, DefaultRules())
	if report.TrackingPixels != 1 {
		t.Fatalf("应识别 1 个跟踪像素，实际 %d", report.TrackingPixels)
	}

	// Simulate the user manually replacing the tracking resource with a
	// local inline placeholder, then rescanning.
	replaced := []byte(`<img src="data:image/png;base64,iVBORw0KGgo=" alt="">`)
	again := Scan(replaced, DefaultRules())
	if again.Total != 0 {
		t.Fatalf("用户替换本地资源后再扫描应为 0，实际 %d", again.Total)
	}
}
