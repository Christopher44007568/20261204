package closeout

// DefaultChecklist 返回四个阶段的默认门槛清单。
// 每个阶段含一个普通门槛项和一个关键门槛项；关键项证据被删除会
// 直接导致已关闭状态失效并回退到待复核。
func DefaultChecklist() map[Stage][]*GateItem {
	return map[Stage][]*GateItem{
		StageCause: {
			{Stage: StageCause, Name: "根因已定位并记录", Key: false},
			{Stage: StageCause, Name: "触发链路已复盘", Key: true},
		},
		StageImpact: {
			{Stage: StageImpact, Name: "影响范围已评估", Key: false},
			{Stage: StageImpact, Name: "业务损失已量化", Key: true},
		},
		StageCorrective: {
			{Stage: StageCorrective, Name: "纠正措施已制定", Key: false},
			{Stage: StageCorrective, Name: "责任人与时限已确认", Key: true},
		},
		StageVerification: {
			{Stage: StageVerification, Name: "验证方案已执行", Key: false},
			{Stage: StageVerification, Name: "复测结果确认有效", Key: true},
		},
	}
}

func cloneGates(src map[Stage][]*GateItem) map[Stage][]*GateItem {
	dst := make(map[Stage][]*GateItem, len(src))
	for stage, items := range src {
		copied := make([]*GateItem, len(items))
		for i, item := range items {
			clone := *item
			copied[i] = &clone
		}
		dst[stage] = copied
	}
	return dst
}

func cloneEvidenceMap(src map[string]*Evidence) map[string]*Evidence {
	dst := make(map[string]*Evidence, len(src))
	for id, ev := range src {
		clone := *ev
		if ev.DeletedAt != nil {
			t := *ev.DeletedAt
			clone.DeletedAt = &t
		}
		dst[id] = &clone
	}
	return dst
}

func cloneEvidence(e *Evidence) *Evidence {
	if e == nil {
		return nil
	}
	clone := *e
	if e.DeletedAt != nil {
		t := *e.DeletedAt
		clone.DeletedAt = &t
	}
	return &clone
}
