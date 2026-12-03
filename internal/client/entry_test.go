package client

import (
	"strings"
	"sync"
	"testing"
)

func TestStaleResponseMovesToHistoryAndCannotOverwriteDone(t *testing.T) {
	store := NewEntryStore()
	entry := store.Entry("dashboard-entry")

	if _, _, err := entry.ApplyResponse("plan-1", "open", 1); err != nil {
		t.Fatalf("apply open: %v", err)
	}
	if _, _, err := entry.ApplyResponse("plan-1", "pending_review", 2); err != nil {
		t.Fatalf("apply pending: %v", err)
	}

	// 旧版本响应迟到：转入历史但不覆盖当前状态。
	_, staleRecord, err := entry.ApplyResponse("plan-1", "open", 1)
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale version should be rejected, got %v", err)
	}
	if staleRecord.Applied {
		t.Fatal("stale record must not be applied")
	}
	current, _ := entry.Current()
	if current.Status != "pending_review" || current.Version != 2 {
		t.Fatalf("current state must remain pending_review v2, got %+v", current)
	}

	// 完成确认到达，进入终端态。
	if _, _, err := entry.ApplyResponse("plan-1", "done", 3); err != nil {
		t.Fatalf("apply done: %v", err)
	}

	// 迟到响应（无论版本新旧）都不能覆盖已确认的 done。
	_, lateRecord, err := entry.ApplyResponse("plan-1", "open", 4)
	if err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("late response must be rejected by terminal guard, got %v", err)
	}
	if lateRecord.Reason != "terminal_state_guard" {
		t.Fatalf("expected terminal_state_guard, got %s", lateRecord.Reason)
	}
	current, _ = entry.Current()
	if current.Status != "done" || current.Version != 3 {
		t.Fatalf("confirmed done must survive late response, got %+v", current)
	}

	history := entry.History()
	if len(history) != 5 {
		t.Fatalf("expected 5 history records (incl. stale ones), got %d", len(history))
	}
	var applied, rejected int
	for _, record := range history {
		if record.Applied {
			applied++
		} else {
			rejected++
		}
	}
	if applied != 3 || rejected != 2 {
		t.Fatalf("expected 3 applied and 2 rejected, got applied=%d rejected=%d", applied, rejected)
	}
}

func TestParallelEntriesProcessIndependently(t *testing.T) {
	store := NewEntryStore()
	entryA := store.Entry("entry-a")
	entryB := store.Entry("entry-b")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for version := 1; version <= 20; version++ {
			status := "open"
			if version == 20 {
				status = "done"
			}
			_, _, _ = entryA.ApplyResponse("plan-x", status, version)
		}
	}()
	go func() {
		defer wg.Done()
		for version := 1; version <= 20; version++ {
			status := "open"
			if version == 20 {
				status = "closed"
			}
			_, _, _ = entryB.ApplyResponse("plan-y", status, version)
		}
	}()
	wg.Wait()

	snapshot := store.SnapshotEntries()
	if snapshot["entry-a"].Status != "done" || snapshot["entry-b"].Status != "closed" {
		t.Fatalf("parallel entries must keep independent terminal states, got %+v", snapshot)
	}
	if len(entryA.History()) != 20 || len(entryB.History()) != 20 {
		t.Fatalf("each entry must retain full response history, got A=%d B=%d",
			len(entryA.History()), len(entryB.History()))
	}

	// 入口 A 已确认 done，迟到响应被拒绝。
	_, _, err := entryA.ApplyResponse("plan-x", "open", 21)
	if err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("late response after done must be rejected, got %v", err)
	}
}

func TestClosedPlanTerminalGuardAcrossEntries(t *testing.T) {
	store := NewEntryStore()
	entry := store.Entry("review-entry")
	if _, _, err := entry.ApplyResponse("plan-9", "reviewing", 5); err != nil {
		t.Fatalf("apply reviewing: %v", err)
	}
	if _, _, err := entry.ApplyResponse("plan-9", "closed", 6); err != nil {
		t.Fatalf("apply closed: %v", err)
	}
	_, record, err := entry.ApplyResponse("plan-9", "reviewing", 7)
	if err == nil {
		t.Fatal("late reviewing response must not overwrite closed confirmation")
	}
	if record.Reason != "terminal_state_guard" || record.Applied {
		t.Fatalf("late response must be recorded as rejected terminal guard, got %+v", record)
	}
	current, _ := entry.Current()
	if current.Status != "closed" {
		t.Fatalf("closed confirmation must persist, got %s", current.Status)
	}
}
