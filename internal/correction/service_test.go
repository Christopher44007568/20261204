package correction

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func validInput() CorrectionInput {
	return CorrectionInput{
		EditionID:   "ed-1",
		ParagraphID: "p-1",
		ChannelIDs:  []string{"ch-web", "ch-pdf"},
		ErrorType:   ErrorFactual,
		CorrectText: "系统在峰值时每秒处理十万个请求。",
		Plan:        "随官网与 PDF 例行更新发布。",
	}
}

func TestCreateAndValidateSelection(t *testing.T) {
	svc := NewService(NewStore())

	c, err := svc.CreateCorrection(validInput(), "entry-a")
	if err != nil {
		t.Fatalf("创建更正失败: %v", err)
	}
	if c.Status != StatusPending {
		t.Fatalf("新更正应为 pending，实际 %s", c.Status)
	}
	if c.OriginalText == "" {
		t.Fatal("应自动记录段落原文")
	}

	bad := validInput()
	bad.ParagraphID = "p-3"
	if _, err := svc.CreateCorrection(bad, "entry-a"); err == nil {
		t.Fatal("段落不属于版本时必须拒绝")
	}

	bad = validInput()
	bad.ChannelIDs = []string{"ch-web", "ch-web"}
	if _, err := svc.CreateCorrection(bad, "entry-a"); err == nil {
		t.Fatal("重复渠道必须拒绝")
	}

	bad = validInput()
	bad.CorrectText = "   "
	if _, err := svc.CreateCorrection(bad, "entry-a"); err == nil {
		t.Fatal("空白更正文本必须拒绝")
	}
}

func TestConflictBlocksReleaseUntilMerged(t *testing.T) {
	svc := NewService(NewStore())

	first, err := svc.CreateCorrection(validInput(), "entry-a")
	if err != nil {
		t.Fatal(err)
	}
	secondInput := validInput()
	secondInput.CorrectText = "系统在峰值时每秒处理十二万个请求。"
	second, err := svc.CreateCorrection(secondInput, "entry-b")
	if err != nil {
		t.Fatal(err)
	}

	conflicts, err := svc.ListConflicts()
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].Resolved {
		t.Fatalf("同一段落两个待发布更正应产生未解决冲突，实际 %+v", conflicts)
	}

	if _, err := svc.GenerateRelease("entry-a"); err == nil {
		t.Fatal("冲突未解决时不能生成发布包")
	}

	merged, err := svc.MergeConflict(MergeInput{
		ConflictID:  conflicts[0].ID,
		KeepID:      first.ID,
		ChannelIDs:  []string{"ch-web", "ch-pdf"},
		ErrorType:   ErrorFactual,
		CorrectText: "系统在峰值时每秒处理十一万个请求。",
		Plan:        "合并后统一发布。",
	}, "entry-a")
	if err != nil {
		t.Fatalf("显式合并失败: %v", err)
	}
	if merged.ID != first.ID {
		t.Fatal("应保留指定的更正")
	}

	other, _ := svc.ListCorrections()
	var mergedAway, kept *Correction
	for i := range other {
		switch other[i].ID {
		case second.ID:
			mergedAway = &other[i]
		case first.ID:
			kept = &other[i]
		}
	}
	if mergedAway == nil || mergedAway.Status != StatusMerged {
		t.Fatal("被合并的更正应保留为 merged 只读历史")
	}
	if kept == nil || kept.CorrectText != "系统在峰值时每秒处理十一万个请求。" {
		t.Fatal("保留更正应采用合并文本")
	}

	pkgs, err := svc.GenerateRelease("entry-a")
	if err != nil {
		t.Fatalf("合并后应可生成发布包: %v", err)
	}
	if len(pkgs) != 2 {
		t.Fatalf("应按渠道生成独立清单，实际 %d 个包", len(pkgs))
	}
	seen := map[string]bool{}
	for _, pkg := range pkgs {
		if seen[pkg.ChannelID] {
			t.Fatalf("渠道 %s 出现重复发布包", pkg.ChannelID)
		}
		seen[pkg.ChannelID] = true
		if len(pkg.Items) != 1 || pkg.Items[0].CorrectionID != first.ID {
			t.Fatalf("发布包清单内容错误: %+v", pkg.Items)
		}
	}
}

func TestWithdrawKeepsOtherCorrection(t *testing.T) {
	svc := NewService(NewStore())

	first, _ := svc.CreateCorrection(validInput(), "entry-a")
	secondIn := validInput()
	secondIn.CorrectText = "另一条更正文本。"
	second, _ := svc.CreateCorrection(secondIn, "entry-b")

	withdrawn, err := svc.WithdrawCorrection(first.ID, "数据待核实", "entry-a")
	if err != nil {
		t.Fatal(err)
	}
	if withdrawn.Status != StatusWithdrawn {
		t.Fatalf("撤回状态错误: %s", withdrawn.Status)
	}

	corrections, _ := svc.ListCorrections()
	var other *Correction
	for i := range corrections {
		if corrections[i].ID == second.ID {
			other = &corrections[i]
		}
	}
	if other == nil || other.Status != StatusPending {
		t.Fatal("撤回一条更正不得删除或改动另一条")
	}

	if conflicts, _ := svc.ListConflicts(); len(conflicts) != 0 {
		t.Fatalf("撤回后冲突应解除，实际 %d", len(conflicts))
	}

	if _, err := svc.WithdrawCorrection(first.ID, "再次撤回", "entry-a"); err == nil {
		t.Fatal("已撤回的记录不能再次撤回")
	}
}

func TestPublishedHistoryIsAppendOnly(t *testing.T) {
	svc := NewService(NewStore())

	c, _ := svc.CreateCorrection(validInput(), "entry-a")
	if _, err := svc.GenerateRelease("entry-a"); err != nil {
		t.Fatal(err)
	}

	published, err := svc.ListCorrections()
	if err != nil {
		t.Fatal(err)
	}
	var rec Correction
	for _, item := range published {
		if item.ID == c.ID {
			rec = item
		}
	}
	if rec.Status != StatusPublished {
		t.Fatalf("发布后状态应为 published，实际 %s", rec.Status)
	}

	if _, err := svc.UpdateCorrection(c.ID, validInput(), "entry-a"); err == nil {
		t.Fatal("已发布记录只读，不能覆盖")
	}

	followUp, err := svc.NewCorrectionOnPublished(c.ID, func() CorrectionInput {
		in := validInput()
		in.CorrectText = "再次核实后的新更正。"
		return in
	}(), "entry-a")
	if err != nil {
		t.Fatalf("已发布段落应允许追加新更正: %v", err)
	}
	if followUp.ID == c.ID || followUp.Status != StatusPending {
		t.Fatal("追加更正必须是全新的待发布记录")
	}

	all, _ := svc.ListCorrections()
	var originalStillPublished bool
	for _, item := range all {
		if item.ID == c.ID && item.Status == StatusPublished {
			originalStillPublished = true
		}
	}
	if !originalStillPublished {
		t.Fatal("历史已发布记录必须原样保留")
	}
}

func TestCheckpointRestoresDraftsWithOwner(t *testing.T) {
	svc := NewService(NewStore())

	c, _ := svc.CreateCorrection(validInput(), "entry-a")
	if _, err := svc.SaveDraft(DraftInput{
		OwnerType: "correction", OwnerID: c.ID,
		EditionID: "ed-1", ParagraphID: "p-1", ChannelIDs: []string{"ch-web"},
		ErrorType: ErrorTypo, CorrectText: "暂存的修订文本", Plan: "暂存计划",
	}, "entry-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveDraft(DraftInput{
		OwnerType: "new-correction", OwnerID: "form-new",
		EditionID: "ed-1", ParagraphID: "p-2", ChannelIDs: []string{"ch-pdf"},
		ErrorType: ErrorOmission, CorrectText: "新申请暂存文本", Plan: "新申请计划",
	}, "entry-b"); err != nil {
		t.Fatal(err)
	}

	cp, err := svc.CreateCheckpoint("编辑前快照", "entry-a")
	if err != nil {
		t.Fatal(err)
	}

	extra := validInput()
	extra.ParagraphID = "p-2"
	extra.CorrectText = "检查点之后的新内容。"
	if _, err := svc.CreateCorrection(extra, "entry-a"); err != nil {
		t.Fatal(err)
	}

	summary, err := svc.RollbackCheckpoint(cp.ID, "entry-a")
	if err != nil {
		t.Fatal(err)
	}
	if summary["corrections"].(int) != 2 {
		t.Fatalf("回滚应恢复到检查点时的更正数量，实际 %v", summary["corrections"])
	}

	drafts, _ := svc.ListDrafts()
	if len(drafts) != 2 {
		t.Fatalf("回滚应恢复两份暂存，实际 %d", len(drafts))
	}
	owners := map[string]bool{}
	for _, d := range drafts {
		if d.OwnerID == "" || d.OwnerType == "" {
			t.Fatal("暂存内容必须记录所属对象")
		}
		owners[d.OwnerType+"/"+d.OwnerID] = true
	}
	if !owners["correction/"+c.ID] || !owners["new-correction/form-new"] {
		t.Fatalf("暂存内容未按所属对象恢复: %v", owners)
	}

	if _, err := svc.RollbackCheckpoint("cp-missing", "entry-a"); err == nil {
		t.Fatal("不存在的检查点应返回错误")
	}
}

func TestConcurrentDualEntryWritesDoNotCorrupt(t *testing.T) {
	svc := NewService(NewStore())

	const writers = 2
	const perWriter = 20
	var wg sync.WaitGroup
	errCh := make(chan error, writers)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(entry string) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				in := validInput()
				in.ChannelIDs = []string{"ch-web"}
				in.CorrectText = "并发写入文本 " + entry + " " + strings.Repeat("x", i%5)
				if _, err := svc.CreateCorrection(in, entry); err != nil {
					errCh <- err
					return
				}
			}
		}(map[bool]string{true: "entry-a", false: "entry-b"}[w == 0])
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("双入口并发写入不应中断: %v", err)
	}

	corrections, _ := svc.ListCorrections()
	if got := len(corrections); got != writers*perWriter+1 {
		t.Fatalf("应保留种子记录 + 全部并发记录，实际 %d", got)
	}

	conflicts, _ := svc.ListConflicts()
	if len(conflicts) != 1 || conflicts[0].Resolved {
		t.Fatalf("同段落并发待发布记录应聚合为单个未解决冲突，实际 %+v", conflicts)
	}

	logs, _ := svc.OperationLog()
	entries := map[string]int{}
	for _, item := range logs {
		entries[item.Entry]++
	}
	if entries["entry-a"] == 0 || entries["entry-b"] == 0 {
		t.Fatalf("操作日志应区分双入口来源: %v", entries)
	}

	seqs := map[int]bool{}
	for _, item := range logs {
		if seqs[item.Seq] {
			t.Fatalf("操作日志序号重复: %d", item.Seq)
		}
		seqs[item.Seq] = true
	}
}

func TestServiceErrorStatus(t *testing.T) {
	var se *ServiceError
	err := badRequest("x")
	if !errors.As(err, &se) || se.Status != 400 {
		t.Fatalf("badRequest 应映射 400，实际 %v", err)
	}
}
