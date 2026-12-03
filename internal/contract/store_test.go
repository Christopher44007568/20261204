package contract

import "testing"

func TestGetRecordReturnsExplicitStatusByBusinessKey(t *testing.T) {
	store := NewStore()
	record, err := store.GetRecord("PO-2026-0001")
	if err != nil {
		t.Fatalf("按业务键查询失败: %v", err)
	}
	if record.StatusLabel != "待审草稿" {
		t.Fatalf("记录状态标签 = %q, want 待审草稿", record.StatusLabel)
	}
	statuses := map[string]ContractLine{}
	for _, line := range record.Lines {
		if line.StatusLabel != StatusLabel(line.Status) {
			t.Fatalf("合同行 %s 缺少明确状态标签", line.ID)
		}
		if line.Synced != IsSynced(line.Status) {
			t.Fatalf("合同行 %s 的 synced 标记与状态不一致", line.ID)
		}
		statuses[line.ID] = line
	}
	if statuses["L2"].Synced {
		t.Fatalf("待审草稿 L2 不能被计作已同步")
	}
	if !statuses["L1"].Synced {
		t.Fatalf("L1 为已同步状态，synced 应为 true")
	}

	if _, err := store.GetRecord("MISSING"); err == nil {
		t.Fatalf("不存在的业务键应返回错误")
	}
}

func TestSeedStatsExcludePendingFromSynced(t *testing.T) {
	store := NewStore()
	record, _ := store.GetRecord("PO-2026-0001")
	want := SyncStats{Total: 4, Synced: 1, PendingReview: 1, Draft: 1, Rejected: 1}
	if record.Stats != want {
		t.Fatalf("初始同步统计 = %+v, want %+v", record.Stats, want)
	}
}

func TestFilterOnlyHidesVisibleRowsAndKeepsStoreIntact(t *testing.T) {
	store := NewStore()
	// 视图 A 只看已同步；视图 B 只看待审草稿。两个视图互不影响。
	viewA, err := store.Filter("PO-2026-0001", FilterRequest{Statuses: []string{StatusSynced}})
	if err != nil {
		t.Fatalf("视图 A 过滤失败: %v", err)
	}
	viewB, err := store.Filter("PO-2026-0001", FilterRequest{Statuses: []string{StatusPendingReview}})
	if err != nil {
		t.Fatalf("视图 B 过滤失败: %v", err)
	}
	if len(viewA.VisibleLines) != 1 || viewA.VisibleLines[0].ID != "L1" || viewA.HiddenCount != 3 {
		t.Fatalf("视图 A 过滤结果异常: %+v", viewA)
	}
	if len(viewB.VisibleLines) != 1 || viewB.VisibleLines[0].ID != "L2" || viewB.HiddenCount != 3 {
		t.Fatalf("视图 B 过滤结果异常: %+v", viewB)
	}

	// 过滤仅隐藏可见项，底层记录仍保留全部 4 行。
	record, _ := store.GetRecord("PO-2026-0001")
	if len(record.Lines) != 4 {
		t.Fatalf("过滤后底层数据被修改，剩余行数 = %d", len(record.Lines))
	}
}

func TestUpdateLineStatusRecomputesStats(t *testing.T) {
	store := NewStore()
	record, err := store.UpdateLineStatus("PO-2026-0001", "L2", StatusSynced)
	if err != nil {
		t.Fatalf("更新合同行失败: %v", err)
	}
	if record.Stats.Synced != 2 || record.Stats.PendingReview != 0 {
		t.Fatalf("状态更新后统计异常: %+v", record.Stats)
	}
	if _, err := store.UpdateLineStatus("PO-2026-0001", "L2", "bogus"); err == nil {
		t.Fatalf("非法状态应被拒绝")
	}
}

func TestRollbackCheckpointAndPendingNotCountedSynced(t *testing.T) {
	store := NewStore()
	result, err := store.Rollback("PO-2026-0001", "CP-2026-10-01")
	if err != nil {
		t.Fatalf("回退检查点失败: %v", err)
	}
	if result.RestoredLineCount != 3 {
		t.Fatalf("恢复行数 = %d, want 3", result.RestoredLineCount)
	}
	// 旧快照中 L2 是草稿，L3 是驳回；回退后统计必须重算，且没有待审/草稿被算作已同步。
	want := SyncStats{Total: 3, Synced: 1, PendingReview: 0, Draft: 1, Rejected: 1}
	if result.Stats != want {
		t.Fatalf("回退后统计 = %+v, want %+v", result.Stats, want)
	}
	for _, line := range result.Record.Lines {
		if line.Status != StatusSynced && line.Synced {
			t.Fatalf("非已同步行 %s 被错误标记为 synced", line.ID)
		}
	}

	record, _ := store.GetRecord("PO-2026-0001")
	if len(record.Lines) != 3 {
		t.Fatalf("回退后当前记录应只剩快照中的 3 行，实际 %d 行", len(record.Lines))
	}

	if _, err := store.Rollback("PO-2026-0001", "NO-SUCH-CP"); err == nil {
		t.Fatalf("不存在的检查点应返回错误")
	}
}

func TestCreateCheckpointCapturesSnapshot(t *testing.T) {
	store := NewStore()
	checkpoint, err := store.CreateCheckpoint("PO-2026-0001", "人工检查点")
	if err != nil {
		t.Fatalf("创建检查点失败: %v", err)
	}
	if len(checkpoint.Snapshot) != 4 {
		t.Fatalf("检查点快照行数 = %d, want 4", len(checkpoint.Snapshot))
	}
	metas, err := store.ListCheckpoints("PO-2026-0001")
	if err != nil || len(metas) != 2 {
		t.Fatalf("检查点列表 = %v, err=%v", metas, err)
	}
}
