package view

import (
	"context"
	"fmt"
	"sort"

	"recttrack/api"
	"recttrack/domain"
)

// View 监管检查整改跟踪的一个同步视图（如本地跟踪视图、监管接口视图）。
type View struct {
	Name       string
	Activities map[string]api.ActivityRecord
	Tasks      map[string]api.TaskRecord
}

// New 创建空视图。
func New(name string) *View {
	return &View{
		Name:       name,
		Activities: make(map[string]api.ActivityRecord),
		Tasks:      make(map[string]api.TaskRecord),
	}
}

// ActivityIDs 返回稳定排序的活动 ID，便于比对与展示。
func (v *View) ActivityIDs() []string {
	ids := make([]string, 0, len(v.Activities))
	for id := range v.Activities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// TaskIDs 返回稳定排序的任务 ID。
func (v *View) TaskIDs() []string {
	ids := make([]string, 0, len(v.Tasks))
	for id := range v.Tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// upsertActivity 按主键写入活动：已存在则原地更新，保持单例、绝不复制。
func (v *View) upsertActivity(rec api.ActivityRecord) string {
	if _, exists := v.Activities[rec.ID]; exists {
		v.Activities[rec.ID] = rec
		return "updated"
	}
	v.Activities[rec.ID] = rec
	return "created"
}

// upsertTask 按主键写入任务：已存在则原地更新，保持单例、绝不复制。
func (v *View) upsertTask(rec api.TaskRecord) string {
	if _, exists := v.Tasks[rec.ID]; exists {
		v.Tasks[rec.ID] = rec
		return "updated"
	}
	v.Tasks[rec.ID] = rec
	return "created"
}

// SyncReport 汇总一次同步中各对象的创建/更新数量。
type SyncReport struct {
	ActivitiesCreated int
	ActivitiesUpdated int
	TasksCreated      int
	TasksUpdated      int
}

// ApplyRemote 用远端视图的对象更新当前视图：
// 同 ID 对象执行更新而不是复制，当前视图中远端已不存在的对象保持不动。
func (v *View) ApplyRemote(remote *View) SyncReport {
	var report SyncReport
	for _, rec := range remote.Activities {
		if v.upsertActivity(rec) == "created" {
			report.ActivitiesCreated++
		} else {
			report.ActivitiesUpdated++
		}
	}
	for _, rec := range remote.Tasks {
		if v.upsertTask(rec) == "created" {
			report.TasksCreated++
		} else {
			report.TasksUpdated++
		}
	}
	return report
}

// SyncFromClient 通过监管接口拉取数据并 upsert 到当前视图，
// 重复同步同一会话时对象被更新而非重复创建。
func (v *View) SyncFromClient(ctx context.Context, client api.Client, sessionID string) (SyncReport, error) {
	activityResp, err := client.ListActivities(ctx, sessionID)
	if err != nil {
		return SyncReport{}, fmt.Errorf("sync activities: %w", err)
	}
	var report SyncReport
	for _, rec := range activityResp.Data {
		if v.upsertActivity(rec) == "created" {
			report.ActivitiesCreated++
		} else {
			report.ActivitiesUpdated++
		}
	}
	for _, rec := range activityResp.Data {
		taskResp, err := client.ListTasks(ctx, sessionID, rec.ID)
		if err != nil {
			return report, fmt.Errorf("sync tasks for activity %q: %w", rec.ID, err)
		}
		for _, task := range taskResp.Data {
			if v.upsertTask(task) == "created" {
				report.TasksCreated++
			} else {
				report.TasksUpdated++
			}
		}
	}
	return report, nil
}

// FromSnapshot 把跟踪器快照转换为接口视图记录。
func FromSnapshot(a domain.Activity, tasks map[string]domain.Task) (api.ActivityRecord, []api.TaskRecord) {
	rec := api.ActivityRecord{
		ID:           a.ID,
		InspectionID: a.InspectionID,
		FindingID:    a.FindingID,
		Title:        a.Title,
		State:        string(a.State),
		TaskCount:    len(a.TaskIDs),
		UpdatedAt:    a.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	taskRecords := make([]api.TaskRecord, 0, len(tasks))
	for _, taskID := range a.TaskIDs {
		task := tasks[taskID]
		taskRecords = append(taskRecords, api.TaskRecord{
			ID:         task.ID,
			ActivityID: task.ActivityID,
			Title:      task.Title,
			Owner:      task.Owner,
			State:      string(task.State),
			DueDate:    task.DueDate.Format("2006-01-02"),
			Evidence:   len(task.EvidenceIDs),
		})
	}
	return rec, taskRecords
}
