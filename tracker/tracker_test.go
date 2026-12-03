package tracker

import (
	"context"
	"errors"
	"testing"
	"time"

	"recttrack/domain"
)

type clockFixture struct {
	t time.Time
}

func (c *clockFixture) now() time.Time { return c.t }

func (c *clockFixture) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestTracker() (*Tracker, *clockFixture) {
	clk := &clockFixture{t: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)}
	return New(clk.now), clk
}

func seedActivityWithTwoTasks(t *testing.T, tr *Tracker) (activityID, taskA, taskB string) {
	t.Helper()
	ctx := context.Background()
	insp, err := tr.CreateInspection(ctx, InspectionSpec{Regulator: "银保监", Subject: "分行"})
	if err != nil {
		t.Fatalf("create inspection: %v", err)
	}
	act, err := tr.CreateActivityFromFinding(ctx, insp.ID, "", "信贷三查不到位")
	if err != nil {
		t.Fatalf("create activity: %v", err)
	}
	due := time.Now().Add(7 * 24 * time.Hour)
	t1, err := tr.AddTask(ctx, TaskSpec{ActivityID: act.ID, Title: "补充贷后检查", Owner: "张三", DueDate: due})
	if err != nil {
		t.Fatalf("add task 1: %v", err)
	}
	t2, err := tr.AddTask(ctx, TaskSpec{ActivityID: act.ID, Title: "完善抵质押登记", Owner: "李四", DueDate: due})
	if err != nil {
		t.Fatalf("add task 2: %v", err)
	}
	return act.ID, t1.ID, t2.ID
}

func approveTask(t *testing.T, tr *Tracker, taskID string) {
	t.Helper()
	ctx := context.Background()
	if _, err := tr.AttachEvidence(ctx, taskID, "rectification", "s3://ev/"+taskID, time.Time{}, nil); err != nil {
		t.Fatalf("attach evidence %s: %v", taskID, err)
	}
	if err := tr.SubmitTask(ctx, taskID); err != nil {
		t.Fatalf("submit %s: %v", taskID, err)
	}
	if err := tr.ApproveTask(ctx, taskID); err != nil {
		t.Fatalf("approve %s: %v", taskID, err)
	}
}

func TestCloseActivityRequiresAllTasksAndReviewEvidence(t *testing.T) {
	tr, _ := newTestTracker()
	ctx := context.Background()
	activityID, taskA, taskB := seedActivityWithTwoTasks(t, tr)

	err := tr.CloseActivity(ctx, activityID)
	if !errors.Is(err, domain.ErrActivityNotReady) {
		t.Fatalf("expected ErrActivityNotReady with open tasks, got %v", err)
	}

	approveTask(t, tr, taskA)
	approveTask(t, tr, taskB)

	err = tr.CloseActivity(ctx, activityID)
	if !errors.Is(err, domain.ErrActivityNotReady) {
		t.Fatalf("expected ErrActivityNotReady without review evidence, got %v", err)
	}

	if _, err := tr.AttachReviewEvidence(ctx, activityID, "review", "s3://review/1", time.Time{}); err != nil {
		t.Fatalf("attach review evidence: %v", err)
	}
	if err := tr.CloseActivity(ctx, activityID); err != nil {
		t.Fatalf("close activity: %v", err)
	}

	act, _, _, err := tr.GetActivity(ctx, activityID)
	if err != nil {
		t.Fatalf("get activity: %v", err)
	}
	if act.State != domain.ActivityClosed {
		t.Fatalf("expected closed, got %s", act.State)
	}
}

func TestReopenTaskRollsActivityBackButKeepsOtherPassed(t *testing.T) {
	tr, _ := newTestTracker()
	ctx := context.Background()
	activityID, taskA, taskB := seedActivityWithTwoTasks(t, tr)
	approveTask(t, tr, taskA)
	approveTask(t, tr, taskB)
	if _, err := tr.AttachReviewEvidence(ctx, activityID, "review", "s3://review/1", time.Time{}); err != nil {
		t.Fatalf("review evidence: %v", err)
	}
	if err := tr.CloseActivity(ctx, activityID); err != nil {
		t.Fatalf("close: %v", err)
	}

	if err := tr.ReopenTask(ctx, taskA, "复查发现材料瑕疵"); err != nil {
		t.Fatalf("reopen: %v", err)
	}

	act, tasks, _, err := tr.GetActivity(ctx, activityID)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if act.State != domain.ActivityPendingReview {
		t.Fatalf("activity should roll back to pending_review, got %s", act.State)
	}
	if tasks[taskA].State != domain.TaskPendingReview {
		t.Fatalf("reopened task should be pending_review, got %s", tasks[taskA].State)
	}
	if tasks[taskB].State != domain.TaskPassed {
		t.Fatalf("other passed task must remain passed, got %s", tasks[taskB].State)
	}
	if tasks[taskA].ReopenCount != 1 {
		t.Fatalf("reopen count = %d, want 1", tasks[taskA].ReopenCount)
	}

	if err := tr.CloseActivity(ctx, activityID); !errors.Is(err, domain.ErrActivityNotReady) {
		t.Fatalf("reopen must block re-close until re-approved, got %v", err)
	}
}

func TestExpiredEvidenceOnlyAffectsReferencingTasks(t *testing.T) {
	tr, clk := newTestTracker()
	ctx := context.Background()
	activityID, taskA, taskB := seedActivityWithTwoTasks(t, tr)

	sharedExpiry := clk.now().Add(24 * time.Hour)
	if _, err := tr.AttachEvidence(ctx, taskA, "report", "s3://ev/a", sharedExpiry, nil); err != nil {
		t.Fatalf("attach ev a: %v", err)
	}
	if _, err := tr.AttachEvidence(ctx, taskB, "report", "s3://ev/b", time.Time{}, nil); err != nil {
		t.Fatalf("attach ev b: %v", err)
	}
	if err := tr.SubmitTask(ctx, taskA); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if err := tr.ApproveTask(ctx, taskA); err != nil {
		t.Fatalf("approve a: %v", err)
	}
	if err := tr.SubmitTask(ctx, taskB); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	if err := tr.ApproveTask(ctx, taskB); err != nil {
		t.Fatalf("approve b: %v", err)
	}

	clk.advance(48 * time.Hour)
	expired, affected, err := tr.SweepExpiredEvidence(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(expired) != 1 || len(affected) != 1 || affected[0] != taskA {
		t.Fatalf("only taskA should be affected, expired=%v affected=%v", expired, affected)
	}

	_, tasks, _, err := tr.GetActivity(ctx, activityID)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if tasks[taskA].State != domain.TaskAwaitingEvidence {
		t.Fatalf("taskA should fall back to awaiting_evidence, got %s", tasks[taskA].State)
	}
	if tasks[taskB].State != domain.TaskPassed {
		t.Fatalf("taskB with non-expiring evidence must stay passed, got %s", tasks[taskB].State)
	}

	// 重新补证后重新校验，通过后可再次复核。
	if _, err := tr.AttachEvidence(ctx, taskA, "report", "s3://ev/a2", time.Time{}, nil); err != nil {
		t.Fatalf("re-attach: %v", err)
	}
	_, tasksAfter, _, err := tr.GetActivity(ctx, activityID)
	if err != nil {
		t.Fatalf("re-snapshot: %v", err)
	}
	if tasksAfter[taskA].State != domain.TaskPendingReview {
		t.Fatalf("fresh evidence should return task to pending_review, got %s", tasksAfter[taskA].State)
	}
	if err := tr.SubmitTask(ctx, taskA); err != nil {
		t.Fatalf("re-submit: %v", err)
	}
	if err := tr.ApproveTask(ctx, taskA); err != nil {
		t.Fatalf("re-approve: %v", err)
	}
}

func TestDeleteTaskDetachesAllReferencesFirst(t *testing.T) {
	tr, _ := newTestTracker()
	ctx := context.Background()
	activityID, taskA, taskB := seedActivityWithTwoTasks(t, tr)
	approveTask(t, tr, taskA)
	approveTask(t, tr, taskB)

	if err := tr.DeleteTask(ctx, taskA); err != nil {
		t.Fatalf("delete: %v", err)
	}

	if _, _, _, err := tr.GetActivity(ctx, activityID); err != nil {
		t.Fatalf("snapshot after delete: %v", err)
	}
	act, tasks, evidences, _ := tr.GetActivity(ctx, activityID)
	if contains(act.TaskIDs, taskA) {
		t.Fatal("deleted task must be detached from activity task list")
	}
	if _, exists := tasks[taskA]; exists {
		t.Fatal("deleted task must not appear in snapshot tasks")
	}
	for _, h := range act.History {
		if h.TaskID == taskA {
			t.Fatalf("history still references deleted task: %+v", h)
		}
	}
	if len(evidences) != 1 {
		t.Fatalf("only the remaining task's evidence should survive, got %d", len(evidences))
	}
	for _, evID := range tasks[taskB].EvidenceIDs {
		if _, ok := evidences[evID]; !ok {
			t.Fatalf("remaining task evidence %s must survive", evID)
		}
	}
	if _, err := tr.mustTask(taskA); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if tasks[taskB].State != domain.TaskPassed {
		t.Fatalf("remaining task must stay passed, got %s", tasks[taskB].State)
	}
}

func TestDeleteTaskOnClosedActivityRollsBackToPendingReview(t *testing.T) {
	tr, _ := newTestTracker()
	ctx := context.Background()
	activityID, taskA, taskB := seedActivityWithTwoTasks(t, tr)
	approveTask(t, tr, taskA)
	approveTask(t, tr, taskB)
	if _, err := tr.AttachReviewEvidence(ctx, activityID, "review", "s3://r", time.Time{}); err != nil {
		t.Fatalf("review: %v", err)
	}
	if err := tr.CloseActivity(ctx, activityID); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := tr.DeleteTask(ctx, taskA); err != nil {
		t.Fatalf("delete: %v", err)
	}
	act, _, _, _ := tr.GetActivity(ctx, activityID)
	if act.State != domain.ActivityPendingReview {
		t.Fatalf("closed activity must roll back when a task is deleted, got %s", act.State)
	}
}

func TestTaskRequiresOwnerAndDueDate(t *testing.T) {
	tr, _ := newTestTracker()
	ctx := context.Background()
	insp, _ := tr.CreateInspection(ctx, InspectionSpec{Regulator: "r", Subject: "s"})
	act, _ := tr.CreateActivityFromFinding(ctx, insp.ID, "", "f")
	if _, err := tr.AddTask(ctx, TaskSpec{ActivityID: act.ID, Title: "t", DueDate: time.Now()}); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("missing owner should fail, got %v", err)
	}
	if _, err := tr.AddTask(ctx, TaskSpec{ActivityID: act.ID, Title: "t", Owner: "张三"}); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("missing due date should fail, got %v", err)
	}
}

func TestSharedEvidenceExpiryHitsBothReferencingTasks(t *testing.T) {
	tr, clk := newTestTracker()
	ctx := context.Background()
	_, taskA, taskB := seedActivityWithTwoTasks(t, tr)
	ev, err := tr.AttachEvidence(ctx, taskA, "report", "s3://shared", clk.now().Add(time.Hour), nil)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	taskBObj, _ := tr.mustTask(taskB)
	taskBObj.EvidenceIDs = append(taskBObj.EvidenceIDs, ev.ID)

	clk.advance(2 * time.Hour)
	_, affected, err := tr.SweepExpiredEvidence(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(affected) != 2 {
		t.Fatalf("both referencing tasks should be affected, got %v", affected)
	}
}
