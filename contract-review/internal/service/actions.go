package service

import (
	"fmt"
	"time"

	"contractreview/internal/domain"
)

// Start 从暂存草稿启动审查（取消后续作也走 ResumeTask，不重建身份）
func (svc *Service) Start(taskID, actor string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status == domain.TaskInReview {
		// 重复执行同类动作：仅记历史，当前操作可继续（幂等）
		svc.appendHistory(t, "start_duplicate", actor, "重复启动：任务已在审查中，历史仅作查看", true)
		_ = svc.store.Persist()
		return cloneTask(t), nil
	}
	if t.Status != domain.TaskDraft {
		return nil, fmt.Errorf("%w: 状态 %s 不能启动审查", ErrInvalidState, t.Status)
	}
	t.Status = domain.TaskInReview
	svc.activateFirstStep(t)
	svc.appendHistory(t, "start", actor, "暂存任务启动审查，任务身份保持不变", false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

func (svc *Service) activateFirstStep(t *domain.ReviewTask) {
	for i := range t.Steps {
		if t.Steps[i].Active && t.Steps[i].Status == domain.StepPending {
			t.Steps[i].Status = domain.StepOpen
			return
		}
	}
}

// SubmitMaterials 提交材料；补件场景下只重开依赖缺失材料的步骤
func (svc *Service) SubmitMaterials(taskID string, codes []string, actor, fileName string) (*domain.ReviewTask, error) {
	if len(codes) == 0 {
		return nil, fmt.Errorf("%w: 未指定材料编码", ErrValidation)
	}
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	codeSet := map[string]bool{}
	for _, c := range codes {
		codeSet[c] = true
	}
	submitted, duplicates := []string{}, []string{}
	now := time.Now()
	for i := range t.Materials {
		mat := &t.Materials[i]
		if !codeSet[mat.Code] {
			continue
		}
		if mat.Submitted {
			duplicates = append(duplicates, mat.Code)
			continue
		}
		mat.Submitted = true
		mat.FileName = fileName
		mat.SubmittedAt = &now
		submitted = append(submitted, mat.Code)
	}
	if len(submitted) == 0 {
		// 全部为重复提交：仅记历史，不改变流程
		svc.appendHistory(t, "submit_duplicate", actor,
			fmt.Sprintf("重复提交材料 %v，历史仅作查看，当前操作保持可继续", codes), true)
		_ = svc.store.Persist()
		return cloneTask(t), nil
	}

	reopened := svc.reopenDependentSteps(t, submitted)
	detail := fmt.Sprintf("提交材料 %v", submitted)
	if len(reopened) > 0 {
		detail += fmt.Sprintf("；仅重开依赖步骤 %v，其他结论保留", reopened)
	}
	if len(duplicates) > 0 {
		detail += fmt.Sprintf("；重复项仅入历史 %v", duplicates)
	}
	svc.appendHistory(t, "submit", actor, detail, false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// reopenDependentSteps 补件只重开依赖该材料、且当前被挂起/驳回的步骤
func (svc *Service) reopenDependentSteps(t *domain.ReviewTask, submittedCodes []string) []string {
	stepAffected := map[string]bool{}
	for _, mat := range t.Materials {
		if !contains(submittedCodes, mat.Code) {
			continue
		}
		for _, stepCode := range mat.DependsSteps {
			stepAffected[stepCode] = true
		}
	}
	reopened := []string{}
	for i := range t.Steps {
		step := &t.Steps[i]
		if !step.Active || !stepAffected[step.Code] {
			continue
		}
		// 仅重开因缺件挂起或曾被驳回的步骤；已通过且未挂起的结论保留
		if step.Status == domain.StepSuspended || step.Status == domain.StepRejected {
			step.Status = domain.StepReopened
			step.Conclusion = ""
			step.PathChanged = false
			reopened = append(reopened, step.Code)
		}
	}
	return reopened
}

// ReviewInput 单步审查入参
type ReviewInput struct {
	StepCode   string `json:"stepCode"`
	Conclusion string `json:"conclusion"`
	Comment    string `json:"comment"`
}

// ReviewStep 执行一个审查步骤的人工结论
func (svc *Service) ReviewStep(taskID string, in ReviewInput, actor string) (*domain.ReviewTask, error) {
	if in.Conclusion != domain.ConclusionPass &&
		in.Conclusion != domain.ConclusionReject &&
		in.Conclusion != domain.ConclusionSuspend {
		return nil, fmt.Errorf("%w: 非法结论 %s", ErrValidation, in.Conclusion)
	}
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status != domain.TaskInReview {
		return nil, fmt.Errorf("%w: 任务状态 %s 下不能执行审查", ErrInvalidState, t.Status)
	}
	idx := -1
	for i := range t.Steps {
		if t.Steps[i].Code == in.StepCode {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("%w: 步骤 %s 不存在", ErrValidation, in.StepCode)
	}
	step := &t.Steps[idx]
	if !step.Active {
		return nil, fmt.Errorf("%w: 步骤 %s 在当前审查路径未启用", ErrValidation, in.StepCode)
	}
	if step.Status != domain.StepOpen && step.Status != domain.StepReopened {
		return nil, fmt.Errorf("%w: 步骤 %s 当前状态 %s 不可审查", ErrInvalidState, step.Code, step.Status)
	}

	now := time.Now()
	step.Reviewer = actor
	step.ReviewedAt = &now
	step.Comment = in.Comment
	switch in.Conclusion {
	case domain.ConclusionPass:
		step.Status = domain.StepPassed
		step.Conclusion = domain.ConclusionPass
		step.PathChanged = false
		svc.appendHistory(t, "review_pass", actor, fmt.Sprintf("步骤【%s】通过%s", step.Name, reconfirmNote(step)), false)
		svc.advance(t)
	case domain.ConclusionReject:
		step.Status = domain.StepRejected
		step.Conclusion = domain.ConclusionReject
		svc.appendHistory(t, "review_reject", actor, fmt.Sprintf("步骤【%s】驳回：%s", step.Name, in.Comment), false)
	case domain.ConclusionSuspend:
		step.Status = domain.StepSuspended
		step.Conclusion = domain.ConclusionSuspend
		svc.appendHistory(t, "review_suspend", actor, fmt.Sprintf("步骤【%s】挂起待补：%s", step.Name, in.Comment), false)
	}
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

func reconfirmNote(step *domain.ReviewStep) string {
	if step.PathChanged {
		return "（路径变化后的重新确认）"
	}
	return ""
}

// advance 自动流转：打开下一个待办步骤；全部启用步骤通过则任务通过并只读归档
func (svc *Service) advance(t *domain.ReviewTask) {
	for i := range t.Steps {
		step := &t.Steps[i]
		if !step.Active {
			continue
		}
		if step.Status == domain.StepPending || step.Status == domain.StepOpen || step.Status == domain.StepReopened {
			step.Status = domain.StepOpen
			return
		}
		if step.Status != domain.StepPassed {
			return
		}
	}
	// 所有启用步骤均已通过
	t.Status = domain.TaskApproved
	t.ReadOnly = true
	now := time.Now()
	t.TerminatedAt = &now
	svc.appendHistory(t, "approved", "system", "全部审查步骤通过，任务通过并转为只读归档", false)
}

func (svc *Service) mustTask(id string) (*domain.ReviewTask, error) {
	t, err := svc.store.GetTask(id)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
