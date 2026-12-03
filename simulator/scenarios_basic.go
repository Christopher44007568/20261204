package simulator

import (
	"errors"

	"incidentcloseout/closeout"
)

// runNormalClose 正常路径：四阶段 8 项门槛逐项满足后成功关闭。
func (m *Simulator) runNormalClose() SimulationReport {
	r := SimulationReport{Path: PathNormalClose, Outcome: OutcomeExpected}
	inc, _ := m.svc.CreateIncident("", "正常关闭事件")
	r.IncidentID = inc.ID

	gates := gateIDs(inc)
	r.Steps = append(r.Steps, m.satisfyAllGates(inc.ID, gates)...)

	snap, err := m.svc.Close(inc.ID, "审核员A", "全部门槛满足，批准关闭")
	r.step("申请关闭", err == nil, errText(err))

	closed, _ := m.svc.GetIncident(inc.ID)
	r.passWhen(err == nil && snap != nil, "全部门槛满足时关闭成功并生成快照")
	r.passWhen(closed.Status == closeout.StatusClosed, "事件状态变为已关闭")
	r.passWhen(len(snap.Gates[closeout.StageVerification]) == 2, "验证证据阶段门槛已封存")
	return r
}

// runGateBlocked 异常路径：缺少验证证据阶段证据，关闭被阻断。
func (m *Simulator) runGateBlocked() SimulationReport {
	r := SimulationReport{Path: PathGateBlocked, Outcome: OutcomeExpected}
	inc, _ := m.svc.CreateIncident("", "门槛未满足事件")
	r.IncidentID = inc.ID

	gates := gateIDs(inc)
	// 只满足前 7 项，留下验证证据阶段最后一个关键项未满足。
	for _, gid := range gates[:len(gates)-1] {
		_, err := m.svc.SubmitEvidence(inc.ID, gid, "证据", "内容")
		r.step("补证 "+gid, err == nil, errText(err))
	}

	_, err := m.svc.Close(inc.ID, "审核员B", "")
	r.step("申请关闭", err != nil, errText(err))

	still, _ := m.svc.GetIncident(inc.ID)
	var blocked *closeout.GateBlockedError
	r.passWhen(errors.As(err, &blocked) && len(blocked.Unmet) == 1,
		"关闭被阻断并精确报告 1 个未满足门槛项")
	r.passWhen(still.Status == closeout.StatusPendingReview, "未满足门槛时保持待复核")
	return r
}

// runKeyEvidenceDelete 异常路径：关闭后删除关键证据，关闭失效并回退。
func (m *Simulator) runKeyEvidenceDelete() SimulationReport {
	r := SimulationReport{Path: PathKeyEvidenceDelete, Outcome: OutcomeExpected}
	inc, _ := m.svc.CreateIncident("", "关键证据删除事件")
	r.IncidentID = inc.ID

	gates := gateIDs(inc)
	r.Steps = append(r.Steps, m.satisfyAllGates(inc.ID, gates)...)
	snap, err := m.svc.Close(inc.ID, "审核员C", "关闭")
	r.step("申请关闭", err == nil, errText(err))

	// 关键证据：验证证据阶段第 2 项（复测结果确认有效）。
	keyGate := gates[len(gates)-1]
	keyEvidence := snap.Gates[closeout.StageVerification][1].Item.EvidenceID
	err = m.svc.DeleteEvidence(inc.ID, keyEvidence)
	r.step("删除关键证据 "+keyEvidence+"("+keyGate+")", err == nil, errText(err))

	after, _ := m.svc.GetIncident(inc.ID)
	oldView, viewErr := m.svc.ViewVersion(inc.ID, 1)
	r.passWhen(after.Status == closeout.StatusPendingReview, "已关闭状态失效并回退到待复核")
	r.passWhen(after.CurrentVersion == 2, "回退生成新的处理版本 v2")
	r.passWhen(viewErr == nil && oldView.Sealed && oldView.Snapshot != nil,
		"旧版本 v1 关闭记录与证据快照仍可回看")

	v2 := after.Versions[2]
	targetUnmet := false
	otherIntact := true
	for _, stage := range closeout.Stages() {
		for _, item := range v2.Gates[stage] {
			if item.ID == keyGate && item.Proven {
				targetUnmet = true
			}
			if item.ID != keyGate && !item.Proven {
				otherIntact = false
			}
		}
	}
	r.passWhen(!targetUnmet, "仅目标关键门槛项回到未满足")
	r.passWhen(otherIntact, "无关门槛步骤进度未被重置")
	return r
}

// runNonKeyRejected 异常路径：关闭后删除非关键证据被拒绝，关闭保持有效。
func (m *Simulator) runNonKeyRejected() SimulationReport {
	r := SimulationReport{Path: PathNonKeyRejected, Outcome: OutcomeExpected}
	inc, _ := m.svc.CreateIncident("", "非关键证据删除事件")
	r.IncidentID = inc.ID

	gates := gateIDs(inc)
	r.Steps = append(r.Steps, m.satisfyAllGates(inc.ID, gates)...)
	snap, _ := m.svc.Close(inc.ID, "审核员D", "关闭")

	nonKeyEvidence := snap.Gates[closeout.StageCause][0].Item.EvidenceID
	err := m.svc.DeleteEvidence(inc.ID, nonKeyEvidence)
	r.step("删除非关键证据 "+nonKeyEvidence, err != nil, errText(err))

	after, _ := m.svc.GetIncident(inc.ID)
	r.passWhen(errors.Is(err, closeout.ErrVersionSealed), "非关键证据删除被拒绝（封存版本不可改写）")
	r.passWhen(after.Status == closeout.StatusClosed && after.CurrentVersion == 1,
		"已关闭状态与版本保持不变")
	return r
}
