package tracker

import (
	"context"
	"fmt"
	"time"

	"recttrack/domain"
)

// recomputeActivityLocked 根据各任务状态推导活动状态：
// 全部通过 -> 待复核；存在待补证 -> 进行中；否则 -> 待复核。
func (t *Tracker) recomputeActivityLocked(a *domain.Activity) {
	allPassed := len(a.TaskIDs) > 0
	hasAwaiting := false
	for _, taskID := range a.TaskIDs {
		switch t.tasks[taskID].State {
		case domain.TaskPassed:
		case domain.TaskAwaitingEvidence:
			hasAwaiting = true
			allPassed = false
		default:
			allPassed = false
		}
	}
	switch {
	case allPassed:
		a.State = domain.ActivityPendingReview
	case hasAwaiting:
		a.State = domain.ActivityOpen
	default:
		a.State = domain.ActivityPendingReview
	}
	a.UpdatedAt = t.now()
}

// SweepExpiredEvidence 扫描过期证据：仅将引用它的任务退回待补证，
// 不引用该证据的任务与其他活动完全不受影响；补证后由提交动作重新校验。
func (t *Tracker) SweepExpiredEvidence(ctx context.Context) (expiredEvidenceIDs []string, affectedTaskIDs []string, err error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	affected := make(map[string]struct{})
	expired := make(map[string]struct{})
	for evID, ev := range t.evidence {
		if !ev.ExpiredAt(now) {
			continue
		}
		expired[evID] = struct{}{}
		for _, task := range t.tasks {
			if !contains(task.EvidenceIDs, evID) {
				continue
			}
			if task.State != domain.TaskAwaitingEvidence {
				task.State = domain.TaskAwaitingEvidence
				task.UpdatedAt = now
				affected[task.ID] = struct{}{}
				a := t.activities[task.ActivityID]
				if a.State == domain.ActivityClosed {
					a.State = domain.ActivityPendingReview
				}
				t.appendHistory(a, "evidence_expired", task.ID, evID, "证据过期，任务退回待补证")
			}
		}
	}
	for id := range expired {
		expiredEvidenceIDs = append(expiredEvidenceIDs, id)
	}
	for id := range affected {
		affectedTaskIDs = append(affectedTaskIDs, id)
	}
	return expiredEvidenceIDs, affectedTaskIDs, nil
}

// AttachReviewEvidence 为活动登记复核证据（关闭活动的前置条件之一）。
func (t *Tracker) AttachReviewEvidence(ctx context.Context, activityID, kind, fileRef string, expiresAt time.Time) (domain.Evidence, error) {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	a, err := t.mustActivity(activityID)
	if err != nil {
		return domain.Evidence{}, err
	}
	ev := domain.Evidence{ID: t.nextID("rev"), Kind: kind, FileRef: fileRef, ExpiresAt: expiresAt, UploadedAt: t.now()}
	if ev.ExpiredAt(t.now()) {
		return domain.Evidence{}, domain.ErrEvidenceExpired
	}
	t.evidence[ev.ID] = &ev
	a.ReviewEvidence = append(a.ReviewEvidence, ev)
	t.appendHistory(a, "review_evidence_attached", "", ev.ID, "复核证据类型: "+kind)
	return ev, nil
}

// CloseActivity 关闭活动：所有整改项必须复核通过，且具备至少一份有效复核证据。
func (t *Tracker) CloseActivity(ctx context.Context, activityID string) error {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	a, err := t.mustActivity(activityID)
	if err != nil {
		return err
	}
	if len(a.TaskIDs) == 0 {
		return fmt.Errorf("%w: 活动 %q 没有整改任务", domain.ErrActivityNotReady, activityID)
	}
	for _, taskID := range a.TaskIDs {
		if t.tasks[taskID].State != domain.TaskPassed {
			return fmt.Errorf("%w: 任务 %q 尚未复核通过", domain.ErrActivityNotReady, taskID)
		}
	}
	if len(a.ReviewEvidence) == 0 {
		return fmt.Errorf("%w: 活动 %q 缺少复核证据", domain.ErrActivityNotReady, activityID)
	}
	for _, ev := range a.ReviewEvidence {
		if ev.ExpiredAt(t.now()) {
			return fmt.Errorf("%w: 复核证据 %q 已过期", domain.ErrActivityNotReady, ev.ID)
		}
	}
	a.State = domain.ActivityClosed
	t.appendHistory(a, "activity_closed", "", "", "全部整改项通过且复核证据齐备")
	return nil
}

// DeleteTask 删除整改任务前，先把它从活动任务列表与历史引用中解除，
// 再清理任务本身及其独占证据，避免任何悬空引用。
func (t *Tracker) DeleteTask(ctx context.Context, taskID string) error {
	_ = ctx
	t.mu.Lock()
	defer t.mu.Unlock()
	task, err := t.mustTask(taskID)
	if err != nil {
		return err
	}
	a := t.activities[task.ActivityID]

	// 1. 从活动任务列表解除引用。
	a.TaskIDs = removeString(a.TaskIDs, taskID)

	// 2. 从历史记录解除引用：清空 TaskID 并追加解除说明。
	for i := range a.History {
		if a.History[i].TaskID == taskID {
			a.History[i].TaskID = ""
			a.History[i].Detail = "[已删除任务] " + a.History[i].Detail
		}
	}

	// 3. 清理仅被该任务引用的证据。
	for _, evID := range task.EvidenceIDs {
		if t.evidenceUsedByOthersLocked(evID, taskID) {
			continue
		}
		delete(t.evidence, evID)
	}

	delete(t.tasks, taskID)
	t.appendHistory(a, "task_deleted", "", "", "任务删除前已解除活动与历史引用: "+taskID)

	// 4. 重新推导活动状态：关闭的活动因整改项被移除而回退到待复核。
	if a.State == domain.ActivityClosed {
		a.State = domain.ActivityPendingReview
	} else {
		t.recomputeActivityLocked(a)
	}
	return nil
}

func (t *Tracker) evidenceUsedByOthersLocked(evidenceID, excludeTaskID string) bool {
	for id, task := range t.tasks {
		if id == excludeTaskID {
			continue
		}
		if contains(task.EvidenceIDs, evidenceID) {
			return true
		}
	}
	return false
}

func contains(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func removeString(list []string, target string) []string {
	out := list[:0]
	for _, v := range list {
		if v != target {
			out = append(out, v)
		}
	}
	return out
}
