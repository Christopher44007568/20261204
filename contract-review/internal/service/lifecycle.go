package service

import (
	"fmt"
	"time"

	"contractreview/internal/domain"
	"contractreview/internal/rules"
)

// RequestSupplement 发起补件：任务进入待补件，缺失材料影响的步骤挂起，其他结论保留
func (svc *Service) RequestSupplement(taskID, actor, comment string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status == domain.TaskSupplementing {
		svc.appendHistory(t, "supplement_duplicate", actor, "重复发起补件：任务已处于待补件，历史仅作查看", true)
		_ = svc.store.Persist()
		return cloneTask(t), nil
	}
	if t.Status != domain.TaskInReview {
		return nil, fmt.Errorf("%w: 状态 %s 不能发起补件", ErrInvalidState, t.Status)
	}
	missing := rules.MissingMaterials(t.Materials)
	if len(missing) == 0 {
		return nil, fmt.Errorf("%w: 材料已齐全，无需补件", ErrInvalidState)
	}
	affected := rules.AffectedSteps(t.Materials, t.Steps)
	suspended := []string{}
	for i := range t.Steps {
		step := &t.Steps[i]
		if step.Active && affected[step.Code] && step.Status != domain.StepPassed {
			step.Status = domain.StepSuspended
			suspended = append(suspended, step.Code)
		}
	}
	t.Status = domain.TaskSupplementing
	svc.appendHistory(t, "request_supplement", actor,
		fmt.Sprintf("发起补件，缺失 %d 项；挂起步骤 %v，其他结论保留。%s", len(missing), suspended, comment), false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// ResumeSupplement 补件完成后重新进入审查；阻断材料未补齐则拒绝，重开的步骤保持最小集合
func (svc *Service) ResumeSupplement(taskID, actor string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status != domain.TaskSupplementing {
		return nil, fmt.Errorf("%w: 状态 %s 不能恢复补件", ErrInvalidState, t.Status)
	}
	blocking := []string{}
	for _, mat := range t.Materials {
		if !mat.Submitted && mat.MissingLevel == domain.MissingBlocking {
			blocking = append(blocking, mat.Code)
		}
	}
	if len(blocking) > 0 {
		return nil, fmt.Errorf("%w: 阻断材料未补齐 %v", ErrInvalidState, blocking)
	}
	t.Status = domain.TaskInReview
	reopened := []string{}
	for i := range t.Steps {
		step := &t.Steps[i]
		if step.Active && step.Status == domain.StepSuspended {
			step.Status = domain.StepReopened
			reopened = append(reopened, step.Code)
		}
	}
	svc.appendHistory(t, "resume_supplement", actor,
		fmt.Sprintf("补件完成重新进入审查，重开步骤 %v，其余结论保留", reopened), false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// ReturnTask 退回业务方：同一任务退回，结论与材料全部保留
func (svc *Service) ReturnTask(taskID, actor, comment string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status == domain.TaskReturned {
		svc.appendHistory(t, "return_duplicate", actor, "重复退回：任务已退回，历史仅作查看", true)
		_ = svc.store.Persist()
		return cloneTask(t), nil
	}
	if t.Status != domain.TaskInReview && t.Status != domain.TaskSupplementing {
		return nil, fmt.Errorf("%w: 状态 %s 不能退回", ErrInvalidState, t.Status)
	}
	t.PrevStatus = t.Status
	t.Status = domain.TaskReturned
	svc.appendHistory(t, "return", actor, fmt.Sprintf("退回业务方修改，材料与已完成结论保留。%s", comment), false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// ReenterTask 退回后重新进入审查
func (svc *Service) ReenterTask(taskID, actor, comment string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status != domain.TaskReturned {
		return nil, fmt.Errorf("%w: 状态 %s 不能重新进入", ErrInvalidState, t.Status)
	}
	t.Status = domain.TaskInReview
	if t.PrevStatus == domain.TaskSupplementing {
		t.Status = domain.TaskSupplementing
	}
	svc.appendHistory(t, "reenter", actor, fmt.Sprintf("退回后重新进入审查，沿用原任务身份。%s", comment), false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// CancelTask 用户取消任务：暂存记录带任务身份，可随时续作
func (svc *Service) CancelTask(taskID, actor, comment string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status == domain.TaskCancelled {
		svc.appendHistory(t, "cancel_duplicate", actor, "重复取消：任务已暂存取消，历史仅作查看", true)
		_ = svc.store.Persist()
		return cloneTask(t), nil
	}
	t.PrevStatus = t.Status
	t.Status = domain.TaskCancelled
	svc.appendHistory(t, "cancel", actor, fmt.Sprintf("用户取消，暂存记录保留任务身份 %s，可续作。%s", t.ID, comment), false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// ResumeTask 续作被取消的暂存任务，恢复取消前状态，身份不变
func (svc *Service) ResumeTask(taskID, actor string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(t); err != nil {
		return nil, err
	}
	if t.Status != domain.TaskCancelled {
		return nil, fmt.Errorf("%w: 状态 %s 不能续作", ErrInvalidState, t.Status)
	}
	restored := t.PrevStatus
	if restored == "" {
		restored = domain.TaskDraft
	}
	t.Status = restored
	t.PrevStatus = ""
	svc.appendHistory(t, "resume", actor, fmt.Sprintf("续作暂存任务，恢复状态 %s，任务身份保持 %s", restored, t.ID), false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// Terminate 用户终止流程：全部内容转只读，仍可查看；重新受理必须新建版本
func (svc *Service) Terminate(taskID, actor, comment string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	t, err := svc.mustTask(taskID)
	if err != nil {
		return nil, err
	}
	if t.ReadOnly {
		svc.appendHistory(t, "terminate_duplicate", actor, "重复终止：任务已只读归档，历史仅作查看", true)
		_ = svc.store.Persist()
		return cloneTask(t), nil
	}
	t.ReadOnly = true
	t.Status = domain.TaskTerminated
	now := time.Now()
	t.TerminatedAt = &now
	svc.appendHistory(t, "terminate", actor, fmt.Sprintf("用户终止流程，全部内容转为只读但可查看。%s", comment), false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

// ReacceptInput 重新受理入参（可变更金额/主体，触发路径变化检查）
type ReacceptInput struct {
	Amount           int64  `json:"amount"`
	Counterparty     string `json:"counterparty"`
	CounterpartyType string `json:"counterpartyType"`
	Type             string `json:"type"`
}

// Reaccept 对只读归档合同重新受理：强制建立新版本；路径变化时旧人工结论需重新确认
func (svc *Service) Reaccept(contractID string, in ReacceptInput, actor string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()

	contract, err := svc.store.GetContract(contractID)
	if err != nil {
		return nil, err
	}
	existing := svc.store.ListTasksByContract(contractID)
	if len(existing) == 0 {
		return nil, fmt.Errorf("%w: 合同无历史受理记录", ErrInvalidState)
	}
	prior := &existing[len(existing)-1]
	if !prior.ReadOnly {
		return nil, fmt.Errorf("%w: 仅终止/通过的只读版本可重新受理，当前版本状态 %s", ErrInvalidState, prior.Status)
	}

	newType := in.Type
	if newType == "" {
		newType = contract.Type
	}
	newPartyType := in.CounterpartyType
	if newPartyType == "" {
		newPartyType = contract.CounterpartyType
	}
	v := CreateContractInput{
		Name:             contract.Name,
		Type:             newType,
		Amount:           in.Amount,
		Counterparty:     in.Counterparty,
		CounterpartyType: newPartyType,
	}
	if v.Counterparty == "" {
		v.Counterparty = contract.Counterparty
	}
	if err := svc.validate(v); err != nil {
		return nil, err
	}

	contract.Type = v.Type
	contract.Amount = v.Amount
	contract.Counterparty = v.Counterparty
	contract.CounterpartyType = v.CounterpartyType

	task := svc.buildTask(contract, prior.Version+1,
		fmt.Sprintf("重新受理（来源 %s v%d）", prior.ID, prior.Version), prior)
	contract.CurrentTaskID = task.ID
	svc.store.SaveContract(contract)
	svc.store.SaveTask(task)

	changed := pathKeyOf(prior) != pathKeyOf(task)
	detail := fmt.Sprintf("重新受理建立新版本 v%d，旧版本 %s 保持只读", task.Version, prior.ID)
	if changed {
		detail += "；金额或主体变化导致审查路径变化，旧人工结论已标记重新确认"
	} else {
		detail += "；审查路径未变化，按全新受理执行"
	}
	svc.appendHistory(task, "reaccept", actor, detail, false)
	if err := svc.store.Persist(); err != nil {
		return nil, err
	}
	return cloneTask(task), nil
}
