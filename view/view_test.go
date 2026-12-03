package view

import (
	"context"
	"testing"

	"recttrack/api"
	"recttrack/simulator"
)

func TestSyncUpdatesExistingObjectsInsteadOfDuplicating(t *testing.T) {
	sim := simulator.New(nil)
	ctx := context.Background()
	sessionID := "session-1"
	sim.SeedActivities(sessionID, api.ActivityRecord{
		ID: "act-1", Title: "旧标题", State: "open", TaskCount: 1,
	})
	sim.SeedTasks(sessionID, api.TaskRecord{
		ID: "task-1", ActivityID: "act-1", Title: "旧任务", Owner: "张三", State: "open",
	})

	local := New("local")
	report, err := local.SyncFromClient(ctx, sim, sessionID)
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if report.ActivitiesCreated != 1 || report.TasksCreated != 1 {
		t.Fatalf("first sync should create objects, got %+v", report)
	}

	// 第二次同步：同一对象更新（如状态变化），不得复制。
	sim.UpdateActivity(sessionID, api.ActivityRecord{
		ID: "act-1", Title: "旧标题", State: "closed", TaskCount: 2,
	})
	report, err = local.SyncFromClient(ctx, sim, sessionID)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if report.ActivitiesCreated != 0 || report.ActivitiesUpdated != 1 {
		t.Fatalf("second sync should update instead of create, got %+v", report)
	}
	if len(local.Activities) != 1 || len(local.Tasks) != 1 {
		t.Fatalf("duplicates detected: activities=%d tasks=%d", len(local.Activities), len(local.Tasks))
	}
	if local.Activities["act-1"].State != "closed" {
		t.Fatalf("activity state not updated: %+v", local.Activities["act-1"])
	}
	if local.Activities["act-1"].TaskCount != 2 {
		t.Fatalf("activity task count not updated: %+v", local.Activities["act-1"])
	}
}

func TestSyncEmptySessionCreatesNothing(t *testing.T) {
	sim := simulator.New(nil)
	local := New("local")
	report, err := local.SyncFromClient(context.Background(), sim, "missing")
	if err != nil {
		t.Fatalf("sync empty: %v", err)
	}
	if report.ActivitiesCreated != 0 || report.TasksCreated != 0 {
		t.Fatalf("empty sample must not materialize objects, got %+v", report)
	}
	if len(local.Activities) != 0 || len(local.Tasks) != 0 {
		t.Fatal("view must stay empty for empty result sample")
	}
}

func TestApplyRemoteTwoViewsUpsert(t *testing.T) {
	local := New("local")
	remote := New("remote")
	remote.upsertActivity(api.ActivityRecord{ID: "a1", State: "open"})
	remote.upsertTask(api.TaskRecord{ID: "t1", State: "open"})

	first := local.ApplyRemote(remote)
	if first.ActivitiesCreated != 1 || first.TasksCreated != 1 {
		t.Fatalf("first apply should create, got %+v", first)
	}

	remote.upsertActivity(api.ActivityRecord{ID: "a1", State: "closed"})
	remote.upsertTask(api.TaskRecord{ID: "t1", State: "passed"})
	second := local.ApplyRemote(remote)
	if second.ActivitiesUpdated != 1 || second.TasksUpdated != 1 ||
		second.ActivitiesCreated != 0 || second.TasksCreated != 0 {
		t.Fatalf("second apply should only update, got %+v", second)
	}
	if len(local.Activities) != 1 || local.Activities["a1"].State != "closed" {
		t.Fatalf("upsert failed: %+v", local.Activities)
	}
	if local.Tasks["t1"].State != "passed" {
		t.Fatalf("task upsert failed: %+v", local.Tasks["t1"])
	}
}
