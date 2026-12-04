package version

import (
	"errors"
	"testing"
	"time"
)

func fakeClock() (*time.Time, func() time.Time) {
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return &base, func() time.Time { return base }
}

func TestPutListDelete(t *testing.T) {
	_, clock := fakeClock()
	store := NewStore(clock)
	store.Put("a", "1")
	store.Put("b", "2")

	if got := len(store.List()); got != 2 {
		t.Fatalf("expected 2 live records, got %d", got)
	}
	if _, err := store.Delete("a"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	live := store.List()
	if len(live) != 1 || live[0].Key != "b" {
		t.Fatalf("unexpected live records after delete: %+v", live)
	}
	if _, err := store.Delete("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestRollbackKeepsDataNewerThanCheckpoint(t *testing.T) {
	now, clock := fakeClock()
	store := NewStore(clock)

	store.Put("title", "old-title")
	store.Put("keep", "v1")
	store.AddCheckpoint("cp1", "发布前检查点")

	// 检查点之后：
	// 1. title 被更新，回滚后必须保留新值；
	*now = now.Add(time.Minute)
	store.Put("title", "new-title")
	// 2. keep 被删除，回滚后必须保持删除；
	*now = now.Add(time.Minute)
	if _, err := store.Delete("keep"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	// 3. added 是检查点后新增的数据，回滚后保留；
	*now = now.Add(time.Minute)
	store.Put("added", "brand-new")

	result, err := store.Rollback("cp1")
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}

	keptKeys := map[string]bool{}
	for _, record := range result.Kept {
		keptKeys[record.Key] = true
	}
	for _, key := range []string{"title", "keep", "added"} {
		if !keptKeys[key] {
			t.Errorf("expected %s to be kept, kept=%v", key, keptKeys)
		}
	}

	title, err := store.Get("title")
	if err != nil || title.Value != "new-title" {
		t.Fatalf("newer title must survive rollback, got %+v err=%v", title, err)
	}
	keep, err := store.Get("keep")
	if err != nil || !keep.Deleted {
		t.Fatalf("newer deletion must survive rollback, got %+v err=%v", keep, err)
	}
	added, err := store.Get("added")
	if err != nil || added.Value != "brand-new" {
		t.Fatalf("newly added record must survive rollback, got %+v err=%v", added, err)
	}
}

func TestRollbackRestoresSnapshotValuesForStaleOverwrites(t *testing.T) {
	now, clock := fakeClock()
	store := NewStore(clock)

	store.Put("stable", "snapshot-value")
	store.Put("doc", "v1")
	store.AddCheckpoint("cp1", "")

	// 模拟陈旧复制写入：值被覆盖但携带的时间戳早于检查点，
	// 回滚时应恢复检查点快照值 v1，而不是保留陈旧覆盖。
	store.current["doc"] = revision{
		value:     "v2-stale",
		updatedAt: now.Add(-time.Minute),
	}
	// 检查点之后新建的 key 不属于任何快照；回滚后应被丢弃。
	*now = now.Add(time.Minute)
	store.Put("only-after-cp", "drop-me")
	store.current["only-after-cp"] = revision{
		value:     "drop-me",
		updatedAt: now.Add(-90 * time.Second),
	}

	result, err := store.Rollback("cp1")
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	stable, err := store.Get("stable")
	if err != nil || stable.Value != "snapshot-value" {
		t.Fatalf("stable record should be restored, got %+v err=%v", stable, err)
	}
	doc, err := store.Get("doc")
	if err != nil || doc.Value != "v1" {
		t.Fatalf("doc should restore snapshot value v1, got %+v err=%v", doc, err)
	}
	if _, err := store.Get("only-after-cp"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("key absent from checkpoint snapshot should be dropped, got err=%v", err)
	}
	if len(result.Restored) == 0 {
		t.Fatalf("expected restored records, got %+v", result)
	}
}

func TestRollbackUnknownCheckpoint(t *testing.T) {
	_, clock := fakeClock()
	store := NewStore(clock)
	if _, err := store.Rollback("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
