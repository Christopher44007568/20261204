package tracker

import (
	"context"
	"time"

	"recttrack/domain"
)

// InspectionSpec 创建监管检查的入参。
type InspectionSpec struct {
	ID        string
	Regulator string
	Subject   string
	Metadata  map[string]string
}

// CreateInspection 登记一次监管检查。
func (t *Tracker) CreateInspection(ctx context.Context, spec InspectionSpec) (domain.Inspection, error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	if spec.ID == "" {
		spec.ID = t.nextID("insp")
	}
	if _, exists := t.inspections[spec.ID]; exists {
		return domain.Inspection{}, dupError("inspection", spec.ID)
	}
	insp := domain.Inspection{
		ID:        spec.ID,
		Regulator: spec.Regulator,
		Subject:   spec.Subject,
		OpenedAt:  t.now(),
		Metadata:  cloneMeta(spec.Metadata),
	}
	t.inspections[insp.ID] = insp
	return insp, nil
}

// CreateActivityFromFinding 把一个检查发现拆分为整改活动。
func (t *Tracker) CreateActivityFromFinding(ctx context.Context, inspectionID, findingID, title string) (domain.Activity, error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.inspections[inspectionID]; !ok {
		return domain.Activity{}, notFoundError("inspection", inspectionID)
	}
	if findingID == "" {
		findingID = t.nextID("find")
	}
	if _, exists := t.findings[findingID]; !exists {
		t.findings[findingID] = domain.Finding{
			ID:           findingID,
			InspectionID: inspectionID,
			Title:        title,
		}
	}
	activityID := t.nextID("act")
	a := &domain.Activity{
		ID:           activityID,
		InspectionID: inspectionID,
		FindingID:    findingID,
		Title:        title,
		State:        domain.ActivityOpen,
		CreatedAt:    t.now(),
		UpdatedAt:    t.now(),
	}
	t.activities[activityID] = a
	t.appendHistory(a, "activity_created", "", "", "检查发现拆分为整改活动")
	return *a, nil
}

// TaskSpec 创建整改任务的入参：责任人、期限必填。
type TaskSpec struct {
	ActivityID string
	Title      string
	Owner      string
	DueDate    time.Time
}

// AddTask 在活动下新增整改任务。
func (t *Tracker) AddTask(ctx context.Context, spec TaskSpec) (domain.Task, error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	a, err := t.mustActivity(spec.ActivityID)
	if err != nil {
		return domain.Task{}, err
	}
	if spec.Owner == "" {
		return domain.Task{}, invalidError("整改任务必须关联责任人")
	}
	if spec.DueDate.IsZero() {
		return domain.Task{}, invalidError("整改任务必须设定期限")
	}
	task := &domain.Task{
		ID:         t.nextID("task"),
		ActivityID: a.ID,
		Title:      spec.Title,
		Owner:      spec.Owner,
		DueDate:    spec.DueDate,
		State:      domain.TaskOpen,
		CreatedAt:  t.now(),
		UpdatedAt:  t.now(),
	}
	t.tasks[task.ID] = task
	a.TaskIDs = append(a.TaskIDs, task.ID)
	t.appendHistory(a, "task_added", task.ID, "", "责任人: "+spec.Owner)
	return *task, nil
}

// AttachEvidence 登记一份证据并关联到整改任务；证据可被多个任务共享引用。
func (t *Tracker) AttachEvidence(ctx context.Context, taskID, kind, fileRef string, expiresAt time.Time, meta map[string]string) (domain.Evidence, error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	task, err := t.mustTask(taskID)
	if err != nil {
		return domain.Evidence{}, err
	}
	if task.State == domain.TaskPassed {
		return domain.Evidence{}, invalidTransitionError("已通过任务需先重新打开才能补证")
	}
	ev := &domain.Evidence{
		ID:         t.nextID("ev"),
		Kind:       kind,
		FileRef:    fileRef,
		ExpiresAt:  expiresAt,
		UploadedAt: t.now(),
		Metadata:   cloneMeta(meta),
	}
	if ev.ExpiredAt(t.now()) {
		return domain.Evidence{}, domain.ErrEvidenceExpired
	}
	t.evidence[ev.ID] = ev
	task.EvidenceIDs = append(task.EvidenceIDs, ev.ID)
	task.UpdatedAt = t.now()
	if task.State == domain.TaskAwaitingEvidence {
		task.State = domain.TaskPendingReview
	}
	a := t.activities[task.ActivityID]
	t.appendHistory(a, "evidence_attached", task.ID, ev.ID, "证据类型: "+kind)
	return *ev, nil
}

// SubmitTask 责任人提交整改，进入待复核；要求至少一份有效证据。
func (t *Tracker) SubmitTask(ctx context.Context, taskID string) error {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	task, err := t.mustTask(taskID)
	if err != nil {
		return err
	}
	if task.State != domain.TaskOpen &&
		task.State != domain.TaskAwaitingEvidence &&
		task.State != domain.TaskPendingReview {
		return invalidTransitionError("仅待整改/待补证/待复核任务可以提交")
	}
	if len(task.EvidenceIDs) == 0 {
		return invalidError("提交前必须上传整改证据")
	}
	validEvidence := 0
	for _, evID := range task.EvidenceIDs {
		if t.evidence[evID].ExpiredAt(t.now()) {
			continue
		}
		validEvidence++
	}
	if validEvidence == 0 {
		task.State = domain.TaskAwaitingEvidence
		task.UpdatedAt = t.now()
		return domain.ErrEvidenceExpired
	}
	task.State = domain.TaskPendingReview
	task.UpdatedAt = t.now()
	t.appendHistory(t.activities[task.ActivityID], "task_submitted", taskID, "", "整改提交复核")
	return nil
}

// ApproveTask 复核通过一个整改任务，并重新计算活动状态。
func (t *Tracker) ApproveTask(ctx context.Context, taskID string) error {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	task, err := t.mustTask(taskID)
	if err != nil {
		return err
	}
	if task.State != domain.TaskPendingReview {
		return invalidTransitionError("仅待复核任务可以复核通过")
	}
	task.State = domain.TaskPassed
	task.UpdatedAt = t.now()
	a := t.activities[task.ActivityID]
	t.appendHistory(a, "task_approved", taskID, "", "整改复核通过")
	t.recomputeActivityLocked(a)
	return nil
}

// ReopenTask 重新打开整改任务：活动回退到待复核，其他已通过任务保持通过。
func (t *Tracker) ReopenTask(ctx context.Context, taskID, reason string) error {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	task, err := t.mustTask(taskID)
	if err != nil {
		return err
	}
	if task.State != domain.TaskPassed {
		return invalidTransitionError("仅复核通过的任务可以重新打开")
	}
	task.State = domain.TaskPendingReview
	task.ReopenCount++
	task.UpdatedAt = t.now()
	a := t.activities[task.ActivityID]
	a.State = domain.ActivityPendingReview
	t.appendHistory(a, "task_reopened", taskID, "", "重新打开原因: "+reason)
	return nil
}

func cloneMeta(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
