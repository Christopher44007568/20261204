package recttrack_test

import (
	"context"
	"testing"
	"time"

	"recttrack/api"
	"recttrack/domain"
	"recttrack/simulator"
	"recttrack/tracker"
	"recttrack/view"
)

func TestEndToEndRectificationLifecycleAndViewSync(t *testing.T) {
	ctx := context.Background()
	clk := &manualClock{t: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)}
	tr := tracker.New(clk.now)
	sim := simulator.New(clk.now)

	// 1. 监管检查登记，检查发现拆分为整改活动与整改任务。
	insp, err := tr.CreateInspection(ctx, tracker.InspectionSpec{Regulator: "金融监管总局", Subject: "某分行"})
	if err != nil {
		t.Fatalf("inspection: %v", err)
	}
	act, err := tr.CreateActivityFromFinding(ctx, insp.ID, "find-1", "贷款资金流向监控不足")
	if err != nil {
		t.Fatalf("activity: %v", err)
	}
	due := clk.t.Add(14 * 24 * time.Hour)
	task1, err := tr.AddTask(ctx, tracker.TaskSpec{ActivityID: act.ID, Title: "补齐资金监控台账", Owner: "王敏", DueDate: due})
	if err != nil {
		t.Fatalf("task1: %v", err)
	}
	task2, err := tr.AddTask(ctx, tracker.TaskSpec{ActivityID: act.ID, Title: "修订资金支付管控细则", Owner: "赵强", DueDate: due})
	if err != nil {
		t.Fatalf("task2: %v", err)
	}

	// 2. 整改并上传证据，复核通过。
	for _, id := range []string{task1.ID, task2.ID} {
		if _, err := tr.AttachEvidence(ctx, id, "rectification", "s3://ev/"+id, time.Time{}, nil); err != nil {
			t.Fatalf("evidence %s: %v", id, err)
		}
		if err := tr.SubmitTask(ctx, id); err != nil {
			t.Fatalf("submit %s: %v", id, err)
		}
		if err := tr.ApproveTask(ctx, id); err != nil {
			t.Fatalf("approve %s: %v", id, err)
		}
	}
	if _, err := tr.AttachReviewEvidence(ctx, act.ID, "review", "s3://review/1", time.Time{}); err != nil {
		t.Fatalf("review evidence: %v", err)
	}
	if err := tr.CloseActivity(ctx, act.ID); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 3. 一项整改重新打开：活动回退到待复核，另一项保持通过。
	if err := tr.ReopenTask(ctx, task1.ID, "审计抽查要求补充凭证"); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	snap, tasks, _, err := tr.GetActivity(ctx, act.ID)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.State != domain.ActivityPendingReview || tasks[task2.ID].State != domain.TaskPassed {
		t.Fatalf("reopen rollback wrong: activity=%s task2=%s", snap.State, tasks[task2.ID].State)
	}

	// 4. 重新整改通过后活动可再次关闭。
	if err := tr.SubmitTask(ctx, task1.ID); err != nil {
		t.Fatalf("resubmit: %v", err)
	}
	if err := tr.ApproveTask(ctx, task1.ID); err != nil {
		t.Fatalf("re-approve: %v", err)
	}
	if err := tr.CloseActivity(ctx, act.ID); err != nil {
		t.Fatalf("re-close: %v", err)
	}

	// 5. 证据过期只影响引用它的任务：给 task2 挂一份短期证据并推进时钟。
	_, err = tr.AttachEvidence(ctx, task2.ID, "supplement", "s3://ev/short", clk.t.Add(24*time.Hour), nil)
	if err != nil {
		// task2 已通过，需先重开才能补证；模拟监管要求追加材料的场景。
		if err := tr.ReopenTask(ctx, task2.ID, "追加佐证材料"); err != nil {
			t.Fatalf("reopen task2: %v", err)
		}
		_, err = tr.AttachEvidence(ctx, task2.ID, "supplement", "s3://ev/short", clk.t.Add(24*time.Hour), nil)
		if err != nil {
			t.Fatalf("short evidence: %v", err)
		}
	}
	clk.advance(48 * time.Hour)
	expired, affected, err := tr.SweepExpiredEvidence(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(expired) != 1 || len(affected) != 1 || affected[0] != task2.ID {
		t.Fatalf("expiry scope wrong: expired=%v affected=%v", expired, affected)
	}
	snap, tasks, _, _ = tr.GetActivity(ctx, act.ID)
	if tasks[task1.ID].State != domain.TaskPassed {
		t.Fatalf("task1 must stay passed, got %s", tasks[task1.ID].State)
	}

	// 6. 删除任务前先解除活动与历史引用。
	if err := tr.DeleteTask(ctx, task2.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	snap, _, _, _ = tr.GetActivity(ctx, act.ID)
	for _, h := range snap.History {
		if h.TaskID == task2.ID {
			t.Fatal("history reference not detached")
		}
	}

	// 7. 两个视图同步：已存在对象更新而不是复制；空结果样例不产生对象。
	activityRec, taskRecs := view.FromSnapshot(snap, tasks)
	sim.SeedActivities("regulator", activityRec)
	for _, rec := range taskRecs {
		sim.SeedTasks("regulator", rec)
	}
	localView := view.New("local")
	report, err := localView.SyncFromClient(ctx, sim, "regulator")
	if err != nil {
		t.Fatalf("first view sync: %v", err)
	}
	if report.ActivitiesCreated != 1 {
		t.Fatalf("expected one created activity, got %+v", report)
	}
	report, err = localView.SyncFromClient(ctx, sim, "regulator")
	if err != nil {
		t.Fatalf("second view sync: %v", err)
	}
	if report.ActivitiesCreated != 0 || report.ActivitiesUpdated != 1 {
		t.Fatalf("resync must update not duplicate, got %+v", report)
	}
	emptyReport, err := localView.SyncFromClient(ctx, sim, "other-session")
	if err != nil {
		t.Fatalf("empty sync: %v", err)
	}
	if emptyReport.ActivitiesCreated != 0 || emptyReport.TasksCreated != 0 {
		t.Fatalf("empty sample must create nothing, got %+v", emptyReport)
	}

	// 模拟器满足 api.Client 契约。
	var _ api.Client = sim
}

type manualClock struct {
	t time.Time
}

func (m *manualClock) now() time.Time { return m.t }

func (m *manualClock) advance(d time.Duration) { m.t = m.t.Add(d) }
