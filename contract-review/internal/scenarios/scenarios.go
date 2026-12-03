package scenarios

import (
	"contractreview/internal/domain"
	"contractreview/internal/rules"
)

// ContractInput 场景生成的合同要素
type ContractInput struct {
	Name             string `json:"name"`
	Type             string `json:"type"`
	Amount           int64  `json:"amount"`
	Counterparty     string `json:"counterparty"`
	CounterpartyType string `json:"counterpartyType"`
}

// Scenario 可切换的边界数据场景
type Scenario struct {
	Key         string        `json:"key"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Boundary    string        `json:"boundary"`
	Input       ContractInput `json:"input"`
	// 场景内置的动作脚本，前端可一键演示完整流程
	Script []ScriptStep `json:"script"`
}

// ScriptStep 场景演示脚本：提交部分材料制造缺件，再补件
type ScriptStep struct {
	Action        string   `json:"action"`
	MaterialCodes []string `json:"materialCodes,omitempty"`
	StepCode      string   `json:"stepCode,omitempty"`
	Conclusion    string   `json:"conclusion,omitempty"`
	Comment       string   `json:"comment,omitempty"`
}

func all() []Scenario {
	return []Scenario{
		{
			Key:         "s1_normal_small",
			Title:       "常规小额采购（下限边界）",
			Description: "金额 5 万元、企业对方。不触发财务/法务/管理步骤，路径最短，用于验证最小审查链。",
			Boundary:    "金额=50000，低于财务阈值 100000",
			Input: ContractInput{
				Name: "办公耗材采购合同", Type: domain.TypePurchase, Amount: 50_000,
				Counterparty: "晨光办公用品有限公司", CounterpartyType: domain.PartyEnterprise,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{rules.MatContractDraft, rules.MatBusinessLic, rules.MatAuthDoc}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass, Comment: "受理信息齐全"},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionPass, Comment: "资质有效"},
				{Action: "review", StepCode: rules.StepArchive, Conclusion: domain.ConclusionPass, Comment: "归档完成"},
			},
		},
		{
			Key:         "s2_finance_boundary",
			Title:       "财务阈值临界（10万整 vs 10万+1）",
			Description: "金额 100001 元，恰好越过财务审查阈值，验证严格大于的边界判定与材料新增。",
			Boundary:    "金额=100001，严格大于财务阈值 100000",
			Input: ContractInput{
				Name: "设备采购合同（临界）", Type: domain.TypePurchase, Amount: 100_001,
				Counterparty: "华科设备有限公司", CounterpartyType: domain.PartyEnterprise,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{
					rules.MatContractDraft, rules.MatBusinessLic, rules.MatAuthDoc,
					rules.MatBudgetProof, rules.MatPriceCompare,
				}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepFinance, Conclusion: domain.ConclusionPass, Comment: "预算已落实"},
				{Action: "review", StepCode: rules.StepArchive, Conclusion: domain.ConclusionPass},
			},
		},
		{
			Key:         "s3_missing_supplement",
			Title:       "缺件补件（仅重开依赖步骤）",
			Description: "大额销售合同，先缺法务意见书与董事会决议触发补件；补齐后只重开法务/管理审批，其他结论保留。",
			Boundary:    "金额=1500000，高于法务阈值；故意缺失 2 项阻断材料",
			Input: ContractInput{
				Name: "大宗产品销售合同", Type: domain.TypeSales, Amount: 1_500_000,
				Counterparty: "恒远商贸集团", CounterpartyType: domain.PartyEnterprise,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{
					rules.MatContractDraft, rules.MatBusinessLic, rules.MatAuthDoc,
					rules.MatBudgetProof, rules.MatRiskAssessment,
				}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepFinance, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepRisk, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepLegal, Conclusion: domain.ConclusionSuspend, Comment: "缺法务意见书，挂起"},
				{Action: "request_supplement", Comment: "请补齐法务意见书、董事会决议"},
				{Action: "submit", MaterialCodes: []string{rules.MatLegalOpinion, rules.MatBoardApproval}},
				{Action: "resume_supplement"},
				{Action: "review", StepCode: rules.StepLegal, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepManagement, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepArchive, Conclusion: domain.ConclusionPass},
			},
		},
		{
			Key:         "s4_return_reenter",
			Title:       "退回后重新进入审查",
			Description: "服务合同被退回业务方修改，重新进入后沿用同一任务，已完成结论保留，从当前步骤继续。",
			Boundary:    "退回/重入状态闭环验证",
			Input: ContractInput{
				Name: "信息技术服务合同", Type: domain.TypeService, Amount: 300_000,
				Counterparty: "云启科技有限公司", CounterpartyType: domain.PartyEnterprise,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{
					rules.MatContractDraft, rules.MatBusinessLic, rules.MatAuthDoc, rules.MatBudgetProof,
				}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass},
				{Action: "return", Comment: "服务范围条款不清，退回修改"},
				{Action: "reenter", Comment: "条款已修订，重新进入"},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepFinance, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepArchive, Conclusion: domain.ConclusionPass},
			},
		},
		{
			Key:         "s5_government",
			Title:       "政府机关对方（特殊备案材料）",
			Description: "政府机关对方触发政府审批文件，且法务步骤在中额档即启用，验证主体维度的路径变化。",
			Boundary:    "主体=government，金额=800000（未达法务金额阈值但仍启用法务）",
			Input: ContractInput{
				Name: "政务平台运维服务合同", Type: domain.TypeService, Amount: 800_000,
				Counterparty: "某市大数据管理局", CounterpartyType: domain.PartyGovernment,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{
					rules.MatContractDraft, rules.MatAuthDoc, rules.MatBudgetProof,
					rules.MatGovApproval,
				}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepFinance, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepLegal, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepArchive, Conclusion: domain.ConclusionPass},
			},
		},
		{
			Key:         "s6_individual_reject",
			Title:       "自然人对方审查驳回",
			Description: "自然人对方需身份证明；资质审查驳回后任务可终止归档为只读，历史全程可查。",
			Boundary:    "主体=individual，驳回→终止只读链路",
			Input: ContractInput{
				Name: "个人咨询服务协议", Type: domain.TypeService, Amount: 30_000,
				Counterparty: "张某某", CounterpartyType: domain.PartyIndividual,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{rules.MatContractDraft, rules.MatIDProof}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionReject, Comment: "身份证明存疑"},
				{Action: "terminate", Comment: "审查不通过，终止流程"},
			},
		},
		{
			Key:         "s7_foreign_realestate",
			Title:       "境外主体 + 不动产（多特殊材料）",
			Description: "境外主体不动产合同同时触发公证认证、权属证明与风控/法务，验证多维度材料叠加。",
			Boundary:    "主体=foreign 且 类型=realestate，金额=600000",
			Input: ContractInput{
				Name: "跨境办公楼租赁合同", Type: domain.TypeRealEstate, Amount: 600_000,
				Counterparty: "Global Holdings Pte. Ltd.", CounterpartyType: domain.PartyForeign,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{
					rules.MatContractDraft, rules.MatBudgetProof, rules.MatRiskAssessment,
					rules.MatForeignCert, rules.MatPropertyCert,
				}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepFinance, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepRisk, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepLegal, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepArchive, Conclusion: domain.ConclusionPass},
			},
		},
		{
			Key:         "s8_party_change_reconfirm",
			Title:       "重新受理：主体变化触发路径变化",
			Description: "原中额企业服务合同终止后重新受理，对方改为境外主体且金额升至 120 万；路径键变化，旧人工结论全部要求重新确认。",
			Boundary:    "跨版本变更：enterprise/800000 → foreign/1200000",
			Input: ContractInput{
				Name: "跨境技术服务合同（重新受理）", Type: domain.TypeService, Amount: 1_200_000,
				Counterparty: "Oversea Tech Ltd.", CounterpartyType: domain.PartyForeign,
			},
			Script: []ScriptStep{
				{Action: "submit", MaterialCodes: []string{
					rules.MatContractDraft, rules.MatBudgetProof, rules.MatRiskAssessment,
					rules.MatLegalOpinion, rules.MatBoardApproval, rules.MatForeignCert,
				}},
				{Action: "start"},
				{Action: "review", StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepQualify, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepFinance, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepRisk, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepLegal, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepManagement, Conclusion: domain.ConclusionPass},
				{Action: "review", StepCode: rules.StepArchive, Conclusion: domain.ConclusionPass},
			},
		},
	}
}

// List 返回全部场景
func List() []Scenario {
	return all()
}

// Get 按 key 获取场景
func Get(key string) (Scenario, bool) {
	for _, sc := range all() {
		if sc.Key == key {
			return sc, true
		}
	}
	return Scenario{}, false
}

// Preview 预览场景对应的规则路径（不创建任务）
func Preview(sc Scenario) domain.RuleResult {
	return rules.Evaluate(rules.Input{
		ContractType:     sc.Input.Type,
		Amount:           sc.Input.Amount,
		CounterpartyType: sc.Input.CounterpartyType,
	})
}
