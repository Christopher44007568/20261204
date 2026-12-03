package rules

// Catalog 是全部合规控制项的模拟目录。
// MinLevel 表示该控制项从哪个风险等级起生效；Categories 为空表示所有采购类别通用。
var Catalog = []ControlItem{
	// 需求环节
	{ID: "D01", Phase: PhaseDemand, Title: "采购需求说明与预算依据", MinLevel: LevelL1, Score: 5},
	{ID: "D02", Phase: PhaseDemand, Title: "供应商资质核查", MinLevel: LevelL1, Categories: []string{CatGoods, CatWorks}, Score: 10},
	{ID: "D03", Phase: PhaseDemand, Title: "三家比价记录", MinLevel: LevelL2, Score: 10, RequiresExplain: true, ExplainLabel: "说明未满足三家比价的原因"},
	{ID: "D04", Phase: PhaseDemand, Title: "采购方式审批（招标/询比/单一来源）", MinLevel: LevelL2, Score: 15},
	{ID: "D05", Phase: PhaseDemand, Title: "关联关系与利益冲突申报", MinLevel: LevelL3, Score: 20, RequiresExplain: true, ExplainLabel: "说明利益冲突排查结论"},
	{ID: "D06", Phase: PhaseDemand, Title: "重大采购立项委员会决议", MinLevel: LevelL3, Score: 15},

	// 采购合同环节
	{ID: "C01", Phase: PhaseContract, Title: "合同模板与法务审查", MinLevel: LevelL1, Score: 10},
	{ID: "C02", Phase: PhaseContract, Title: "合同金额与预算一致性核对", MinLevel: LevelL1, Score: 10},
	{ID: "C03", Phase: PhaseContract, Title: "付款条款与资金计划匹配", MinLevel: LevelL2, Score: 15},
	{ID: "C04", Phase: PhaseContract, Title: "履约保函/保证金条款", MinLevel: LevelL2, Categories: []string{CatWorks, CatGoods}, Score: 10},
	{ID: "C05", Phase: PhaseContract, Title: "违约与争议解决条款专项审查", MinLevel: LevelL3, Score: 20, RequiresExplain: true, ExplainLabel: "说明争议条款的法务意见"},
	{ID: "C06", Phase: PhaseContract, Title: "重大合同集体决策纪要", MinLevel: LevelL3, Score: 15},

	// 验收环节
	{ID: "A01", Phase: PhaseAccept, Title: "到货/交付确认单", MinLevel: LevelL1, Score: 5},
	{ID: "A02", Phase: PhaseAccept, Title: "质量检验报告", MinLevel: LevelL1, Categories: []string{CatGoods, CatWorks}, Score: 10},
	{ID: "A03", Phase: PhaseAccept, Title: "服务成果验收意见", MinLevel: LevelL1, Categories: []string{CatService}, Score: 10},
	{ID: "A04", Phase: PhaseAccept, Title: "分期付款里程碑验收", MinLevel: LevelL2, Score: 15},
	{ID: "A05", Phase: PhaseAccept, Title: "第三方审计或监造报告", MinLevel: LevelL3, Score: 20, RequiresExplain: true, ExplainLabel: "说明第三方报告结论"},
}

var catalogByID = func() map[string]ControlItem {
	m := make(map[string]ControlItem, len(Catalog))
	for _, item := range Catalog {
		m[item.ID] = item
	}
	return m
}()

// FindItem 按控制项 ID 查找目录定义。
func FindItem(id string) (ControlItem, bool) {
	item, ok := catalogByID[id]
	return item, ok
}

func (item ControlItem) appliesTo(category string) bool {
	if len(item.Categories) == 0 {
		return true
	}
	for _, cat := range item.Categories {
		if cat == category {
			return true
		}
	}
	return false
}
