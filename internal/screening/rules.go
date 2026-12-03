package screening

import (
	"fmt"
	"sort"
)

// Rule is one eligibility check. DependsOn lists the application fields the
// rule reads, which drives incremental recomputation on field edits.
type Rule interface {
	ID() string
	Name() string
	Category() string
	Version() int
	DependsOn() []string
	Eval(f ApplicationFields) (passed bool, message string)
}

type baseRule struct {
	id, name, category string
	version            int
	depends            []string
	eval               func(ApplicationFields) (bool, string)
}

func (b baseRule) ID() string                              { return b.id }
func (b baseRule) Name() string                            { return b.name }
func (b baseRule) Category() string                        { return b.category }
func (b baseRule) Version() int                            { return b.version }
func (b baseRule) DependsOn() []string                     { return b.depends }
func (b baseRule) Eval(f ApplicationFields) (bool, string) { return b.eval(f) }

// DefaultRules returns the built-in fund eligibility rule set.
func DefaultRules() []Rule {
	return []Rule{
		baseRule{
			id: "R001", name: "申请人类型允许", category: "applicant_type", version: 1,
			depends: []string{FieldApplicantType},
			eval: func(f ApplicationFields) (bool, string) {
				switch f.ApplicantType {
				case ApplicantEnterprise, ApplicantResearchOrg, ApplicantStartup:
					return true, "申请人类型在允许范围内"
				default:
					return false, fmt.Sprintf("申请人类型 %q 不具备基金申请资格", f.ApplicantType)
				}
			},
		},
		baseRule{
			id: "R002", name: "地区在基金覆盖范围", category: "region", version: 1,
			depends: []string{FieldRegion},
			eval: func(f ApplicationFields) (bool, string) {
				allowed := map[string]bool{"east": true, "south": true, "north": true, "west": true}
				if allowed[f.Region] {
					return true, "地区在基金覆盖范围内"
				}
				return false, fmt.Sprintf("地区 %q 不在基金覆盖范围", f.Region)
			},
		},
		baseRule{
			id: "R003", name: "项目阶段符合资助窗口", category: "project_stage", version: 1,
			depends: []string{FieldProjectStage},
			eval: func(f ApplicationFields) (bool, string) {
				switch f.ProjectStage {
				case StageSeed, StagePrototype, StagePilot:
					return true, "项目阶段处于资助窗口"
				default:
					return false, fmt.Sprintf("项目阶段 %q 不在资助窗口内", f.ProjectStage)
				}
			},
		},
		baseRule{
			id: "R004", name: "注册资本达到门槛", category: "unit", version: 1,
			depends: []string{FieldRegisteredCapital, FieldApplicantType},
			eval: func(f ApplicationFields) (bool, string) {
				threshold := 1000000.0
				if f.ApplicantType == ApplicantStartup {
					threshold = 100000.0
				}
				if f.ApplicantType == ApplicantResearchOrg {
					return true, "科研机构免注册资本门槛"
				}
				if f.RegisteredCapital >= threshold {
					return true, fmt.Sprintf("注册资本 %.0f 达到门槛 %.0f", f.RegisteredCapital, threshold)
				}
				return false, fmt.Sprintf("注册资本 %.0f 低于门槛 %.0f", f.RegisteredCapital, threshold)
			},
		},
		baseRule{
			id: "R005", name: "经营年限满足要求", category: "unit", version: 1,
			depends: []string{FieldOperatingYears, FieldApplicantType},
			eval: func(f ApplicationFields) (bool, string) {
				if f.ApplicantType == ApplicantStartup || f.ApplicantType == ApplicantResearchOrg {
					return true, "初创/科研机构豁免经营年限要求"
				}
				if f.OperatingYears >= 2 {
					return true, fmt.Sprintf("经营年限 %d 年满足要求", f.OperatingYears)
				}
				return false, fmt.Sprintf("经营年限 %d 年不足，要求满 2 年", f.OperatingYears)
			},
		},
		baseRule{
			id: "R006", name: "信用评级达标", category: "unit", version: 1,
			depends: []string{FieldCreditRating},
			eval: func(f ApplicationFields) (bool, string) {
				ranks := map[string]int{"C": 1, "B": 2, "BB": 3, "A": 4, "AA": 5, "AAA": 6}
				got, ok := ranks[f.CreditRating]
				if !ok {
					return false, fmt.Sprintf("信用评级 %q 无法识别", f.CreditRating)
				}
				if got >= ranks["BB"] {
					return true, fmt.Sprintf("信用评级 %s 达到 BB 及以上", f.CreditRating)
				}
				return false, fmt.Sprintf("信用评级 %s 低于 BB", f.CreditRating)
			},
		},
		baseRule{
			id: "R007", name: "必备材料齐全", category: "materials", version: 1,
			depends: []string{FieldMaterials},
			eval: func(f ApplicationFields) (bool, string) {
				required := []string{"business_license", "project_plan"}
				var missing []string
				for _, mtype := range required {
					if _, ok := f.Materials[mtype]; !ok {
						missing = append(missing, mtype)
					}
				}
				if len(missing) == 0 {
					return true, "必备材料齐全"
				}
				sort.Strings(missing)
				return false, fmt.Sprintf("缺少必备材料: %v", missing)
			},
		},
		baseRule{
			id: "R008", name: "自筹资金比例达标", category: "unit", version: 1,
			depends: []string{FieldSelfFundedRatio, FieldProjectBudget},
			eval: func(f ApplicationFields) (bool, string) {
				if f.SelfFundedRatio >= 0.3 {
					return true, fmt.Sprintf("自筹比例 %.0f%% 达到 30%%", f.SelfFundedRatio*100)
				}
				return false, fmt.Sprintf("自筹比例 %.0f%% 低于 30%%", f.SelfFundedRatio*100)
			},
		},
		baseRule{
			id: "R009", name: "既往资助次数未超限", category: "unit", version: 1,
			depends: []string{FieldPriorGrantCount},
			eval: func(f ApplicationFields) (bool, string) {
				if f.PriorGrantCount <= 2 {
					return true, fmt.Sprintf("既往资助 %d 次，未超过 2 次上限", f.PriorGrantCount)
				}
				return false, fmt.Sprintf("既往资助 %d 次，超过 2 次上限", f.PriorGrantCount)
			},
		},
	}
}
