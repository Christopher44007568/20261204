package ecr

func commonFields() []Field {
	return []Field{
		{Key: "title", Label: "变更标题", Type: "text", Required: true,
			Help: "一句话概括本次工程变更"},
		{Key: "applicant", Label: "申请人", Type: "text", Required: true},
		{Key: "department", Label: "申请部门", Type: "text", Required: true},
		{Key: "changeObject", Label: "变更对象", Type: "text", Required: true,
			Help: "例如产品编号 / 图号 / BOM 编号，切换对象后旧记录转为只读"},
		{Key: "reason", Label: "变更原因", Type: "textarea", Required: true},
		{Key: "effectiveDate", Label: "期望生效日期", Type: "date", Required: false},
	}
}

func branchConfigs() []BranchConfig {
	return []BranchConfig{
		{
			Type:        "design",
			Name:        "设计变更",
			Description: "图纸、规格或产品结构发生变化",
			Fields: []Field{
				{Key: "drawingNo", Label: "图纸编号", Type: "text", Required: true},
				{Key: "drawingVersion", Label: "图纸版本（如 A/2）", Type: "text", Required: true},
				{Key: "changeContent", Label: "设计变更内容", Type: "textarea", Required: true},
				{Key: "impactAnalysis", Label: "结构 / 性能影响分析", Type: "textarea", Required: true},
			},
			Evidence: []EvidenceRequirement{
				{Key: "evDrawing", Label: "新版图纸（图号 + 版本）", Required: true},
				{Key: "evCalc", Label: "设计计算 / 仿真报告", Required: true},
				{Key: "evReview", Label: "设计评审记录", Required: false},
			},
			Steps: []ConfirmStep{
				{Key: "designReview", Label: "设计评审确认"},
				{Key: "standardCheck", Label: "标准化审查"},
				{Key: "chiefApprove", Label: "总工程师批准"},
			},
		},
		{
			Type:        "process",
			Name:        "工艺变更",
			Description: "加工方法、工艺流程或工装发生变化",
			Fields: []Field{
				{Key: "processRoute", Label: "原工艺流程", Type: "textarea", Required: true},
				{Key: "newRoute", Label: "新工艺流程", Type: "textarea", Required: true},
				{Key: "toolingChange", Label: "工装 / 设备调整说明", Type: "textarea", Required: false},
				{Key: "taktImpact", Label: "节拍 / 产能影响", Type: "select",
					Options: []string{"无影响", "提升", "下降"}, Required: true},
			},
			Evidence: []EvidenceRequirement{
				{Key: "evProcessCard", Label: "新工艺卡片 / 作业指导书", Required: true},
				{Key: "evTrial", Label: "试生产验证记录", Required: true},
			},
			Steps: []ConfirmStep{
				{Key: "processVerify", Label: "工艺验证"},
				{Key: "qualityConfirm", Label: "质量会签"},
				{Key: "productionApprove", Label: "生产部门批准"},
			},
		},
		{
			Type:        "material",
			Name:        "物料替代",
			Description: "原材料或元器件的替代料切换",
			Fields: []Field{
				{Key: "oldMaterial", Label: "原物料编码 / 规格", Type: "text", Required: true},
				{Key: "newMaterial", Label: "替代物料编码 / 规格", Type: "text", Required: true},
				{Key: "inventoryStrategy", Label: "库存消化策略", Type: "textarea", Required: true},
				{Key: "supplierQualify", Label: "供应商资质结论", Type: "select",
					Options: []string{"已认证", "认证中", "未认证"}, Required: true},
			},
			Evidence: []EvidenceRequirement{
				{Key: "evCompare", Label: "物料对比 / 承认书", Required: true},
				{Key: "evSample", Label: "样品检验报告", Required: true},
				{Key: "evReliability", Label: "可靠性试验报告", Required: false},
			},
			Steps: []ConfirmStep{
				{Key: "sampleConfirm", Label: "样品确认"},
				{Key: "supplierAudit", Label: "供应商审核"},
				{Key: "procurementApprove", Label: "采购批准"},
			},
		},
	}
}
