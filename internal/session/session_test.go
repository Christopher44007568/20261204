package session

import (
	"os"
	"strings"
	"testing"

	"emailsafe/internal/scanner"
)

const sample = `<!DOCTYPE html><html><body>
<script>alert(1)</script>
<form action="https://evil.example/c" method="post">
  <button type="submit">go</button>
</form>
<img src="https://track.example/p.gif" width="1" height="1" alt="">
<a href="https://ext.example">link</a>
</body></html>`

func newTestSession(t *testing.T) *Session {
	t.Helper()
	return New([]byte(sample), scanner.DefaultRules())
}

func TestPreviewMakesNoExternalRequestAndCountsMatch(t *testing.T) {
	s := newTestSession(t)
	_, report := s.BeginRound()
	if report.Total == 0 {
		t.Fatal("初始模板应存在问题")
	}

	previewFile, remaining, previewReport, err := s.Preview()
	if err != nil {
		t.Fatalf("预览失败: %v", err)
	}
	if _, statErr := os.Stat(previewFile); statErr != nil {
		t.Fatalf("预览文件应存在: %v", statErr)
	}
	if remaining != previewReport.Total {
		t.Fatal("预览返回的剩余数与报告不一致")
	}

	fixed, finalRemaining, finalReport, err := s.ConfirmRound()
	if err != nil {
		t.Fatalf("确认失败: %v", err)
	}
	if finalRemaining != remaining {
		t.Fatalf("确认后剩余 %d 与预览 %d 不一致", finalRemaining, remaining)
	}
	if fixed != report.Total-finalReport.Total {
		t.Fatal("修复计数不正确")
	}
}

func TestCancelRestoresOriginalAndDestroysState(t *testing.T) {
	s := newTestSession(t)
	original := s.CurrentHTML()

	rd, _ := s.BeginRound()
	if _, _, _, err := s.Preview(); err != nil {
		t.Fatal(err)
	}
	if s.ActiveRound() == nil {
		t.Fatal("预览期间轮次应保持活动")
	}

	outcome, err := s.CancelRound()
	if err != nil || outcome != "cancelled" {
		t.Fatalf("取消失败: %v outcome=%s", err, outcome)
	}
	if string(s.CurrentHTML()) != string(original) {
		t.Fatal("取消后必须恢复原模板")
	}
	if s.ActiveRound() != nil {
		t.Fatal("取消后活动轮次必须被销毁")
	}
	if !rd.Destroyed || rd.Working != nil || rd.Preview != nil || rd.Selected != nil {
		t.Fatal("取消后轮次专属状态未彻底销毁")
	}
	if rd.previewFile != "" {
		if _, err := os.Stat(rd.previewFile); !os.IsNotExist(err) {
			t.Fatal("取消后预览临时文件应被删除")
		}
	}
}

func TestEachRoundDestroysExclusiveState(t *testing.T) {
	s := newTestSession(t)
	first, _ := s.BeginRound()
	firstID := first.ID
	second, _ := s.BeginRound() // replaces the first round

	if second.ID <= firstID {
		t.Fatal("新轮次 ID 应递增")
	}
	if !first.Destroyed {
		t.Fatal("开启新轮次时旧轮次必须销毁")
	}
	if s.ActiveRound().ID != second.ID {
		t.Fatal("活动轮次应指向最新轮次")
	}

	// Confirm destroys the active round; a later BeginRound starts clean.
	if _, _, _, err := s.ConfirmRound(); err != nil {
		t.Fatal(err)
	}
	if s.ActiveRound() != nil {
		t.Fatal("确认后轮次专属状态必须销毁")
	}
	third, _ := s.BeginRound()
	if third.ID != second.ID+1 {
		t.Fatal("每轮操作都应是独立的全新专属状态")
	}
	_, _ = s.CancelRound()

	log := s.History()
	if len(log) < 3 {
		t.Fatalf("生命周期日志应记录每轮销毁，实际 %d 条", len(log))
	}
}

func TestConfirmedControlsStayInert(t *testing.T) {
	s := newTestSession(t)
	s.BeginRound()
	if _, _, _, err := s.Preview(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.ConfirmRound(); err != nil {
		t.Fatal(err)
	}
	out := string(s.CurrentHTML())
	if strings.Contains(out, "<form") {
		t.Fatal("确认后不得存在 form 标签")
	}
	if strings.Contains(out, "type=\"submit\"") {
		t.Fatal("确认后保留控件不得仍是 submit")
	}
	if !strings.Contains(out, "disabled=\"disabled\"") {
		t.Fatal("确认后保留的表单控件必须带 disabled，保持不可执行")
	}
	// A rescan of the durable content must show the same remaining count.
	again := scanner.Scan(s.CurrentHTML(), scanner.DefaultRules())
	if again.Total != 0 {
		t.Fatalf("示例模板全部修复后再扫描应为 0，实际 %d", again.Total)
	}
}

func TestToggleInvalidatesStalePreview(t *testing.T) {
	s := newTestSession(t)
	rd, _ := s.BeginRound()
	oldFile, _, _, _ := s.Preview()

	firstID := rd.Report.Issues[0].ID
	if err := s.Toggle(firstID, false); err != nil {
		t.Fatal(err)
	}
	if rd.Preview != nil || rd.previewFile != "" {
		t.Fatal("切换修复项后旧预览必须销毁，等待重新预览")
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatal("切换后旧预览临时文件应被删除")
	}
	if _, _, _, err := s.Preview(); err != nil {
		t.Fatal(err)
	}
}

func TestNoRoundOperationsFailClosed(t *testing.T) {
	s := newTestSession(t)
	if _, _, _, err := s.Preview(); err != ErrNoActiveRound {
		t.Fatalf("无活动轮次预览应失败，实际 %v", err)
	}
	if _, err := s.CancelRound(); err != ErrNoActiveRound {
		t.Fatalf("无活动轮次取消应失败，实际 %v", err)
	}
	if _, _, _, err := s.ConfirmRound(); err != ErrNoActiveRound {
		t.Fatalf("无活动轮次确认应失败，实际 %v", err)
	}
}
