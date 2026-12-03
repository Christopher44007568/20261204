package rules

import (
	"fmt"

	"contractreview/internal/domain"
)

// 金额分档阈值（元）：>10万 触发财务审查；>100万 触发法务审查与管理审批
const (
	ThresholdFinance = 100_000
	ThresholdLegal   = 1_000_000
)

// 审查步骤编码
const (
	StepIntake     = "intake"     // 受理登记
	StepQualify    = "qualify"    // 主体资质
	StepFinance    = "finance"    // 财务审查
	StepLegal      = "legal"      // 法务审查
	StepRisk       = "risk"       // 风控复核
	StepManagement = "management" // 管理审批
	StepArchive    = "archive"    // 归档
)

// 材料编码
const (
	MatContractDraft  = "contract_draft"
	MatBusinessLic    = "business_license"
	MatAuthDoc        = "authorization"
	MatBudgetProof    = "budget_proof"
	MatPriceCompare   = "price_compare"
	MatLegalOpinion   = "legal_opinion"
	MatRiskAssessment = "risk_assessment"
	MatBoardApproval  = "board_approval"
	MatGovApproval    = "gov_approval_doc"
	MatIDProof        = "id_proof"
	MatForeignCert    = "foreign_cert"
	MatPropertyCert   = "property_cert"
)

type matSpec struct {
	code         string
	name         string
	missingLevel string
	steps        []string
	when         func(Input) bool
}

type stepSpec struct {
	code   string
	name   string
	order  int
	manual bool
	when   func(Input) bool
}

// Input 规则引擎输入
type Input struct {
	ContractType     string
	Amount           int64
	CounterpartyType string
}

var materialCatalog = []matSpec{
	{MatContractDraft, "合同文本草案", domain.MissingBlocking, []string{StepIntake}, func(Input) bool { return true }},
	{MatBusinessLic, "营业执照/主体资格证明", domain.MissingBlocking, []string{StepQualify}, func(i Input) bool {
		return i.CounterpartyType == domain.PartyEnterprise
	}},
	{MatAuthDoc, "授权委托书", domain.MissingSuppl, []string{StepQualify}, func(i Input) bool {
		return i.CounterpartyType == domain.PartyEnterprise || i.CounterpartyType == domain.PartyGovernment
	}},
	{MatBudgetProof, "预算/资金来源证明", domain.MissingBlocking, []string{StepFinance}, func(i Input) bool {
		return i.Amount > ThresholdFinance
	}},
	{MatPriceCompare, "比价/招投标材料", domain.MissingSuppl, []string{StepFinance, StepRisk}, func(i Input) bool {
		return i.ContractType == domain.TypePurchase && i.Amount > ThresholdFinance
	}},
	{MatLegalOpinion, "法务审查意见书", domain.MissingBlocking, []string{StepLegal}, func(i Input) bool {
		return i.Amount > ThresholdLegal
	}},
	{MatRiskAssessment, "风险评估报告", domain.MissingBlocking, []string{StepRisk}, func(i Input) bool {
		return i.Amount > ThresholdLegal || i.CounterpartyType == domain.PartyForeign
	}},
	{MatBoardApproval, "董事会/管理层决议", domain.MissingBlocking, []string{StepManagement}, func(i Input) bool {
		return i.Amount > ThresholdLegal
	}},
	{MatGovApproval, "政府审批/备案文件", domain.MissingBlocking, []string{StepQualify, StepLegal}, func(i Input) bool {
		return i.CounterpartyType == domain.PartyGovernment
	}},
	{MatIDProof, "身份证明与履约能力声明", domain.MissingBlocking, []string{StepQualify}, func(i Input) bool {
		return i.CounterpartyType == domain.PartyIndividual
	}},
	{MatForeignCert, "境外主体公证认证文件", domain.MissingBlocking, []string{StepQualify, StepLegal}, func(i Input) bool {
		return i.CounterpartyType == domain.PartyForeign
	}},
	{MatPropertyCert, "不动产权属证明", domain.MissingBlocking, []string{StepQualify, StepLegal}, func(i Input) bool {
		return i.ContractType == domain.TypeRealEstate
	}},
}

var stepCatalog = []stepSpec{
	{StepIntake, "受理登记", 10, false, func(Input) bool { return true }},
	{StepQualify, "主体资质审查", 20, true, func(Input) bool { return true }},
	{StepFinance, "财务审查", 30, true, func(i Input) bool { return i.Amount > ThresholdFinance }},
	{StepRisk, "风控复核", 40, true, func(i Input) bool {
		return i.Amount > ThresholdLegal || i.CounterpartyType == domain.PartyForeign
	}},
	{StepLegal, "法务审查", 50, true, func(i Input) bool {
		return i.Amount > ThresholdLegal ||
			i.CounterpartyType == domain.PartyForeign ||
			i.CounterpartyType == domain.PartyGovernment ||
			i.ContractType == domain.TypeRealEstate
	}},
	{StepManagement, "管理审批", 60, true, func(i Input) bool { return i.Amount > ThresholdLegal }},
	{StepArchive, "归档", 70, false, func(Input) bool { return true }},
}

// AmountTier 返回金额档位描述
func AmountTier(amount int64) string {
	switch {
	case amount <= ThresholdFinance:
		return "常规（≤10万）"
	case amount <= ThresholdLegal:
		return "中额（10万<金额≤100万）"
	default:
		return "大额（>100万）"
	}
}

// Evaluate 根据合同要素计算材料清单与审查路径
func Evaluate(in Input) domain.RuleResult {
	mats := make([]domain.Material, 0, len(materialCatalog))
	for _, spec := range materialCatalog {
		if !spec.when(in) {
			continue
		}
		mats = append(mats, domain.Material{
			Code:         spec.code,
			Name:         spec.name,
			Required:     spec.missingLevel != domain.MissingSuggestion,
			MissingLevel: spec.missingLevel,
			DependsSteps: append([]string(nil), spec.steps...),
			Submitted:    false,
		})
	}

	steps := make([]domain.ReviewStep, 0, len(stepCatalog))
	for _, spec := range stepCatalog {
		active := spec.when(in)
		status := domain.StepSkipped
		if active {
			status = domain.StepPending
		}
		steps = append(steps, domain.ReviewStep{
			Code:        spec.code,
			Name:        spec.name,
			Order:       spec.order,
			Active:      active,
			Manual:      spec.manual,
			Status:      status,
			DependsMats: materialsForStep(mats, spec.code),
		})
	}

	return domain.RuleResult{
		AmountTier: AmountTier(in.Amount),
		PathKey:    fmt.Sprintf("%s|%s|%s", in.ContractType, tierKey(in.Amount), in.CounterpartyType),
		Materials:  mats,
		Steps:      steps,
	}
}

func tierKey(amount int64) string {
	switch {
	case amount <= ThresholdFinance:
		return "t1"
	case amount <= ThresholdLegal:
		return "t2"
	default:
		return "t3"
	}
}

func materialsForStep(mats []domain.Material, step string) []string {
	out := []string{}
	for _, mat := range mats {
		for _, dep := range mat.DependsSteps {
			if dep == step {
				out = append(out, mat.Code)
				break
			}
		}
	}
	return out
}

// MissingMaterials 返回未提交材料
func MissingMaterials(mats []domain.Material) []domain.Material {
	out := []domain.Material{}
	for _, mat := range mats {
		if !mat.Submitted {
			out = append(out, mat)
		}
	}
	return out
}

// AffectedSteps 计算缺失材料所影响的、且当前已启用的审查步骤
func AffectedSteps(mats []domain.Material, steps []domain.ReviewStep) map[string]bool {
	affected := map[string]bool{}
	for _, mat := range mats {
		if mat.Submitted {
			continue
		}
		for _, stepCode := range mat.DependsSteps {
			for _, step := range steps {
				if step.Code == stepCode && step.Active {
					affected[stepCode] = true
				}
			}
		}
	}
	return affected
}
