package service

import (
	"fmt"

	"contractreview/internal/domain"
	"contractreview/internal/scenarios"
)

// ContractView 合同聚合视图（含全部受理版本）
type ContractView struct {
	Contract domain.Contract     `json:"contract"`
	Tasks    []domain.ReviewTask `json:"tasks"`
}

func (svc *Service) ListContracts() []ContractView {
	svc.store.Lock()
	defer svc.store.Unlock()

	contracts := svc.store.ListContracts()
	views := make([]ContractView, 0, len(contracts))
	for _, c := range contracts {
		views = append(views, ContractView{
			Contract: c,
			Tasks:    svc.store.ListTasksByContract(c.ID),
		})
	}
	return views
}

func (svc *Service) GetTask(taskID string) (*domain.ReviewTask, error) {
	svc.store.Lock()
	defer svc.store.Unlock()
	t, err := svc.store.GetTask(taskID)
	if err != nil {
		return nil, err
	}
	return cloneTask(t), nil
}

func (svc *Service) GetContract(contractID string) (*ContractView, error) {
	svc.store.Lock()
	defer svc.store.Unlock()
	c, err := svc.store.GetContract(contractID)
	if err != nil {
		return nil, err
	}
	return &ContractView{Contract: *c, Tasks: svc.store.ListTasksByContract(contractID)}, nil
}

// PlayScenario 按场景边界数据创建合同并执行内置演示脚本，返回最终任务
func (svc *Service) PlayScenario(key, actor string) (*domain.ReviewTask, error) {
	sc, ok := scenarios.Get(key)
	if !ok {
		return nil, fmt.Errorf("%w: 场景 %s 不存在", ErrValidation, key)
	}
	_, task, err := svc.CreateContract(CreateContractInput{
		Name:             sc.Input.Name,
		Type:             sc.Input.Type,
		Amount:           sc.Input.Amount,
		Counterparty:     sc.Input.Counterparty,
		CounterpartyType: sc.Input.CounterpartyType,
		ScenarioKey:      key,
	}, actor)
	if err != nil {
		return nil, err
	}
	for _, step := range sc.Script {
		switch step.Action {
		case "submit":
			task, err = svc.SubmitMaterials(task.ID, step.MaterialCodes, actor, "场景演练材料.pdf")
		case "start":
			task, err = svc.Start(task.ID, actor)
		case "review":
			task, err = svc.ReviewStep(task.ID, ReviewInput{
				StepCode:   step.StepCode,
				Conclusion: step.Conclusion,
				Comment:    step.Comment,
			}, actor)
		case "request_supplement":
			task, err = svc.RequestSupplement(task.ID, actor, step.Comment)
		case "resume_supplement":
			task, err = svc.ResumeSupplement(task.ID, actor)
		case "return":
			task, err = svc.ReturnTask(task.ID, actor, step.Comment)
		case "reenter":
			task, err = svc.ReenterTask(task.ID, actor, step.Comment)
		case "terminate":
			task, err = svc.Terminate(task.ID, actor, step.Comment)
		}
		if err != nil {
			return nil, fmt.Errorf("场景脚本在 %s 步骤失败: %w", step.Action, err)
		}
	}
	return task, nil
}
