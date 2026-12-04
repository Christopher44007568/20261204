package plan

import (
	"fmt"
	"time"
)

// Engine 执行发布回滚并记录操作日志。
type Engine struct {
	Logs []LogEntry
}

func (e *Engine) log(action, version, stepID, filters, errMsg string) {
	e.Logs = append(e.Logs, LogEntry{
		Timestamp: time.Now(),
		Action:    action,
		Version:   version,
		StepID:    stepID,
		Filters:   filters,
		Error:     errMsg,
	})
}

// ApplyUpdate 应用表单变更；已确认(Confirmed)步骤的决定不得被推翻。
func (e *Engine) ApplyUpdate(p *Plan, next *Plan, filters string) error {
	if p.Failed {
		// 失败后：只读记录不得被修改，已确认决定不得推翻。
		for _, old := range p.Steps {
			if !old.Confirmed && !old.ReadOnly {
				continue
			}
			ns := stepByID(next.Steps, old.ID)
			if ns == nil || ns.Status != old.Status || ns.Confirmed != old.Confirmed {
				e.log("update_rejected", p.Version, old.ID, filters,
					"失败后此前结果为只读记录，不得推翻已确认决定")
				return fmt.Errorf("步骤 %s 已锁定为只读，变更被拒绝", old.ID)
			}
		}
	}
	*p = *next
	p.UpdatedAt = time.Now()
	e.log("update", p.Version, "", filters, "")
	return nil
}

// Run 依次执行回滚步骤。failAt 非空时模拟该步骤失败，
// 用于本地测试：后端返回空结果样例，可在本地重试。
// 某一步骤失败后，此前结果转为只读记录。
func (e *Engine) Run(p *Plan, failAt, filters string) []Step {
	if issues := Validate(p); HasBlocking(issues) {
		e.log("run_rejected", p.Version, "", filters, "存在阻止提交的一致性问题")
		return nil
	}
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.ReadOnly {
			continue // 只读记录不再执行
		}
		s.Status = StepRunning
		if s.ID == failAt {
			s.Status = StepFailed
			p.Failed = true
			e.log("step_failed", p.Version, s.ID, filters, "步骤执行失败")
			for j := 0; j < i; j++ {
				p.Steps[j].ReadOnly = true // 此前结果转为只读
			}
			return p.Steps
		}
		s.Status = StepSucceeded
		s.Confirmed = true
		e.log("step_succeeded", p.Version, s.ID, filters, "")
	}
	e.log("run_completed", p.Version, "", filters, "")
	return p.Steps
}

// EmptyResultSample 本地测试用的空结果样例。
func EmptyResultSample(version string) map[string]any {
	return map[string]any{
		"version": version,
		"steps":   []any{},
		"retry":   true,
	}
}
