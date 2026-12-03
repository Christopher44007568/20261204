package simulator

import (
	"errors"

	"incidentcloseout/closeout"
)

// runReopenVersion 异常路径：关闭后重新打开，生成新处理版本且旧证据可回看。
func (m *Simulator) runReopenVersion() SimulationReport {
	r := SimulationReport{Path: PathReopenVersion, Outcome: OutcomeExpected}
	inc, _ := m.svc.CreateIncident("", "重新打开事件")
	r.IncidentID = inc.ID

	gates := gateIDs(inc)
	r.Steps = append(r.Steps, m.satisfyAllGates(inc.ID, gates)...)
	snap, err := m.svc.Close(inc.ID, "审核员E", "首次关闭")
	r.step("首次关闭", err == nil, errText(err))

	nv, err := m.svc.Reopen(inc.ID, "回归问题复现，重新核查")
	r.step("重新打开", err == nil, errText(err))

	after, _ := m.svc.GetIncident(inc.ID)
	old, _ := m.svc.ViewVersion(inc.ID, 1)
	record, recErr := m.svc.GetCloseRecord(inc.ID, 1)
	r.passWhen(err == nil && nv.Version == 2, "重新打开创建新处理版本 v2")
	r.passWhen(after.Status == closeout.StatusPendingReview, "新版本状态为待复核")
	r.passWhen(old.Sealed && len(old.Snapshot.Evidences) == len(snap.Evidences),
		"旧版本 v1 关闭证据完整保留可查看")
	r.passWhen(recErr == nil && record.Version == 1, "旧版本关闭记录仍可回看")

	// 新版本可继续补证并再次关闭，且不影响旧快照。
	_, err = m.svc.SubmitEvidence(inc.ID, gates[0], "新证据", "回归后的补充核查")
	r.step("新版本补证", err == nil, errText(err))
	r.Steps = append(r.Steps, m.satisfyAllGates(inc.ID, gates)...)
	_, err = m.svc.Close(inc.ID, "审核员E", "二次关闭")
	r.step("新版本再次关闭", err == nil, errText(err))

	old2, _ := m.svc.ViewVersion(inc.ID, 1)
	r.passWhen(err == nil, "新版本可独立完成再次关闭")
	r.passWhen(old2.Snapshot.CloseReason == "首次关闭", "新版本关闭未覆盖旧版本快照")
	return r
}

// runSnapshotImmutable 异常路径：尝试改写封存版本均被拒绝，快照保持不变。
func (m *Simulator) runSnapshotImmutable() SimulationReport {
	r := SimulationReport{Path: PathSnapshotImmutable, Outcome: OutcomeExpected}
	inc, _ := m.svc.CreateIncident("", "快照不可改写事件")
	r.IncidentID = inc.ID

	gates := gateIDs(inc)
	r.Steps = append(r.Steps, m.satisfyAllGates(inc.ID, gates)...)
	snap, _ := m.svc.Close(inc.ID, "审核员F", "封存关闭")

	// 尝试对已封存当前版本直接补证。
	_, err := m.svc.SubmitEvidence(inc.ID, gates[0], "违规补证", "x")
	r.step("封存版本直接补证", err != nil, errText(err))

	// 外部持有快照并尝试篡改，再从服务回看，内部快照应不变。
	snap.CloseReason = "被外部篡改"
	snap.Evidences = nil
	view, _ := m.svc.ViewVersion(inc.ID, 1)

	// 历史版本证据删除也应被拒绝：取一个非关键门槛的绑定证据。
	anyEvidence := view.Snapshot.Gates[closeout.StageCause][0].Item.EvidenceID
	errDel := m.svc.DeleteEvidence(inc.ID, anyEvidence)
	r.step("删除历史快照证据", errDel != nil, errText(errDel))

	r.passWhen(errors.Is(err, closeout.ErrVersionSealed), "封存版本拒绝写入")
	r.passWhen(errors.Is(errDel, closeout.ErrVersionSealed), "历史快照证据仅作查看")
	r.passWhen(view.Snapshot.CloseReason == "封存关闭" && len(view.Snapshot.Evidences) > 0,
		"内部旧快照不受外部对象篡改影响")
	return r
}

// runSourceDeleted 异常路径：源对象删除后历史只读，当前核查操作仍可继续。
func (m *Simulator) runSourceDeleted() SimulationReport {
	r := SimulationReport{Path: PathSourceDeleted, Outcome: OutcomeExpected}
	inc, _ := m.svc.CreateIncident("", "源对象删除事件")
	r.IncidentID = inc.ID

	gates := gateIDs(inc)
	// 先完成一轮关闭，留下可回看的历史版本。
	r.Steps = append(r.Steps, m.satisfyAllGates(inc.ID, gates)...)
	_, _ = m.svc.Close(inc.ID, "审核员G", "源对象删除前关闭")
	_, _ = m.svc.Reopen(inc.ID, "源对象将被归档删除")

	err := m.svc.DeleteSource(inc.ID)
	r.step("删除源对象", err == nil, errText(err))

	// 历史版本仍可查看。
	old, viewErr := m.svc.ViewVersion(inc.ID, 1)
	_, recErr := m.svc.GetCloseRecord(inc.ID, 1)
	r.passWhen(viewErr == nil && old.Sealed && recErr == nil, "源对象删除后历史版本与关闭记录仅作查看")

	// 显式重新打开属于历史变更，源对象删除后被拒绝。
	_, errReopen := m.svc.Reopen(inc.ID, "不应允许")
	r.step("源对象删除后重新打开", errReopen != nil, errText(errReopen))
	r.passWhen(errors.Is(errReopen, closeout.ErrSourceDeleted), "源对象删除后拒绝生命周期变更")

	// 当前处理版本的核查操作仍可继续：逐项补证后正常关闭。
	steps := m.satisfyAllGates(inc.ID, gates)
	r.Steps = append(r.Steps, steps...)
	_, errClose := m.svc.Close(inc.ID, "审核员G", "源对象删除后的当前版本关闭")
	r.step("当前版本继续核查并关闭", errClose == nil, errText(errClose))

	after, _ := m.svc.GetIncident(inc.ID)
	r.passWhen(errClose == nil && after.Status == closeout.StatusClosed,
		"源对象删除不阻断当前关闭核查操作")
	r.passWhen(after.SourceDeleted && len(after.Versions) >= 2, "历史版本全部保留可回看")
	return r
}
