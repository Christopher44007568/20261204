package service

import (
	"errors"
	"fmt"
	"time"

	"contractreview/internal/domain"
	"contractreview/internal/rules"
	"contractreview/internal/scenarios"
	"contractreview/internal/store"
)

var (
	ErrReadOnly     = errors.New("任务已只读（终止/通过归档），不能继续操作；重新受理请建立新版本")
	ErrInvalidState = errors.New("当前任务状态不允许该操作")
	ErrValidation   = errors.New("参数校验失败")
)

// Service 合同受理审查工作流服务
type Service struct {
	store *store.Store
}

func New(st *store.Store) *Service {
	return &Service{store: st}
}

// CreateContractInput 创建合同/受理任务入参
type CreateContractInput struct {
	Name             string `json:"name"`
	Type             string `json:"type"`
	Amount           int64  `json:"amount"`
	Counterparty     string `json:"counterparty"`
	CounterpartyType string `json:"counterpartyType"`
	ScenarioKey      string `json:"scenarioKey,omitempty"`
}

func validContractType(t string) bool {
	switch t {
	case domain.TypePurchase, domain.TypeSales, domain.TypeService, domain.TypeRealEstate:
		return true
	}
	return false
}

func validPartyType(t string) bool {
	switch t {
	case domain.PartyEnterprise, domain.PartyGovernment, domain.PartyIndividual, domain.PartyForeign:
		return true
	}
	return false
}

func (svc *Service) validate(in CreateContractInput) error {
	if in.Name == "" || in.Counterparty == "" {
		return fmt.Errorf("%w: 合同名称与对方名称不能为空", ErrValidation)
	}
	if !validContractType(in.Type) {
		return fmt.Errorf("%w: 非法合同类型 %s", ErrValidation, in.Type)
	}
	if !validPartyType(in.CounterpartyType) {
		return fmt.Errorf("%w: 非法对方主体类型 %s", ErrValidation, in.CounterpartyType)
	}
	if in.Amount < 0 {
		return fmt.Errorf("%w: 金额不能为负", ErrValidation)
	}
	return nil
}

// CreateContract 新建合同并建立首个受理版本（暂存草稿，带任务身份）
func (svc *Service) CreateContract(in CreateContractInput, actor string) (*domain.Contract, *domain.ReviewTask, error) {
	if err := svc.validate(in); err != nil {
		return nil, nil, err
	}
	svc.store.Lock()
	defer svc.store.Unlock()

	seq := svc.store.NextContractSeq()
	contract := &domain.Contract{
		ID:               fmt.Sprintf("C%04d", seq),
		Code:             fmt.Sprintf("HT-2026-%04d", seq),
		Name:             in.Name,
		Type:             in.Type,
		Amount:           in.Amount,
		Currency:         "CNY",
		Counterparty:     in.Counterparty,
		CounterpartyType: in.CounterpartyType,
		CreatedAt:        time.Now(),
	}
	task := svc.buildTask(contract, 1, "新建受理", nil)
	contract.CurrentTaskID = task.ID
	svc.store.SaveContract(contract)
	svc.store.SaveTask(task)
	svc.appendHistory(task, "create", actor, fmt.Sprintf("建立受理任务 %s（v%d，暂存）", task.ID, task.Version), false)
	if err := svc.store.Persist(); err != nil {
		return nil, nil, err
	}
	return contract, cloneTask(task), nil
}

// buildTask 依据合同快照构建新版本任务（规则引擎计算路径）
func (svc *Service) buildTask(c *domain.Contract, version int, source string, prior *domain.ReviewTask) *domain.ReviewTask {
	result := rules.Evaluate(rules.Input{
		ContractType:     c.Type,
		Amount:           c.Amount,
		CounterpartyType: c.CounterpartyType,
	})
	now := time.Now()
	taskSeq := svc.store.NextTaskSeq()
	task := &domain.ReviewTask{
		ID:         fmt.Sprintf("T%06d", taskSeq),
		ContractID: c.ID,
		Version:    version,
		Status:     domain.TaskDraft,
		Source:     source,
		Snapshot: domain.ContractSnapshot{
			Type:             c.Type,
			Amount:           c.Amount,
			CounterpartyType: c.CounterpartyType,
			ContractCode:     c.Code,
		},
		Materials: result.Materials,
		Steps:     result.Steps,
		History:   []domain.ActionRecord{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	// 重新受理：若审查路径变化，沿用步骤编码但人工结论一律标记需重新确认
	if prior != nil {
		svc.markReconfirm(task, prior, result.PathKey)
	}
	return task
}

// markReconfirm 路径变化时，把旧版本人工结论迁移为“待重新确认”，其余结论不迁移
func (svc *Service) markReconfirm(task, prior *domain.ReviewTask, newPathKey string) {
	priorPath := pathKeyOf(prior)
	if priorPath == newPathKey {
		return
	}
	priorByCode := map[string]domain.ReviewStep{}
	for _, step := range prior.Steps {
		priorByCode[step.Code] = step
	}
	for i := range task.Steps {
		step := &task.Steps[i]
		if !step.Active || !step.Manual {
			continue
		}
		if old, ok := priorByCode[step.Code]; ok && old.Status == domain.StepPassed {
			step.Status = domain.StepOpen
			step.PathChanged = true
			step.Conclusion = ""
			step.Comment = fmt.Sprintf("路径变化（%s → %s），原人工结论需重新确认", priorPath, newPathKey)
		}
	}
}

func pathKeyOf(t *domain.ReviewTask) string {
	return rules.Evaluate(rules.Input{
		ContractType:     t.Snapshot.Type,
		Amount:           t.Snapshot.Amount,
		CounterpartyType: t.Snapshot.CounterpartyType,
	}).PathKey
}

func (svc *Service) appendHistory(t *domain.ReviewTask, action, actor, detail string, duplicate bool) {
	t.History = append(t.History, domain.ActionRecord{
		ID:        svc.store.NextActionID(),
		TaskID:    t.ID,
		Action:    action,
		Actor:     actor,
		Detail:    detail,
		Duplicate: duplicate,
		CreatedAt: time.Now(),
	})
	t.UpdatedAt = time.Now()
}

func cloneTask(t *domain.ReviewTask) *domain.ReviewTask {
	cp := *t
	cp.Materials = append([]domain.Material(nil), t.Materials...)
	cp.Steps = append([]domain.ReviewStep(nil), t.Steps...)
	cp.History = append([]domain.ActionRecord(nil), t.History...)
	return &cp
}

// ensureWritable 只读守卫：终止/通过的任务永久只读
func ensureWritable(t *domain.ReviewTask) error {
	if t.ReadOnly {
		return ErrReadOnly
	}
	return nil
}

// ScenarioPreview 预览场景将生成的规则路径
func (svc *Service) ScenarioPreview(key string) (scenarios.Scenario, domain.RuleResult, error) {
	sc, ok := scenarios.Get(key)
	if !ok {
		return scenarios.Scenario{}, domain.RuleResult{}, fmt.Errorf("%w: 场景 %s 不存在", ErrValidation, key)
	}
	return sc, scenarios.Preview(sc), nil
}
