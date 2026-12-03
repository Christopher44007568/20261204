package closeout

import (
	"fmt"
	"time"
)

// evaluateItem 依据在档证据实时判定门槛项是否满足：
// 仅当绑定证据存在且未被软删除时成立。
func (s *Service) evaluateItem(item *GateItem, evidence map[string]*Evidence) bool {
	if item.EvidenceID == "" {
		return false
	}
	ev, ok := evidence[item.EvidenceID]
	return ok && !ev.Deleted
}

func findItem(v *Version, gateItemID string) (*GateItem, bool) {
	for _, items := range v.Gates {
		for _, item := range items {
			if item.ID == gateItemID {
				return item, true
			}
		}
	}
	return nil, false
}

// SubmitEvidence 为指定门槛项补证。只更新目标门槛项，
// 其他阶段与门槛项的进度保持不变（补证不重置无关步骤）。
func (s *Service) SubmitEvidence(id, gateItemID, title, content string) (*Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	inc, err := s.requireIncident(id)
	if err != nil {
		return nil, err
	}
	// 源对象删除后，当前版本的核查操作仍可继续；只拦截封存版本。
	v, err := s.currentWorkingVersion(inc)
	if err != nil {
		return nil, err
	}
	item, ok := findItem(v, gateItemID)
	if !ok {
		return nil, fmt.Errorf("%w：%s", ErrGateItemNotFound, gateItemID)
	}

	s.evSeq++
	evID := fmt.Sprintf("E%03d", s.evSeq)
	ev := &Evidence{
		ID: evID, GateItemID: gateItemID, Title: title,
		Content: content, CreatedAt: s.clock.Now(),
	}
	v.Evidence[evID] = ev
	// 仅目标门槛项受影响，无关步骤不被重置。
	item.EvidenceID = evID
	item.Proven = s.evaluateItem(item, v.Evidence)
	return cloneEvidence(ev), nil
}

// DeleteEvidence 删除证据。
//   - 待复核版本：软删除证据并仅重置其绑定的目标门槛项。
//   - 已关闭版本：封存版本不可改写；若删除的是关键证据，则强制失效：
//     生成新处理版本、状态回退待复核，旧关闭快照原样保留。
//   - 非关键证据不影响已关闭状态，删除请求被拒绝。
func (s *Service) DeleteEvidence(id, evidenceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	inc, err := s.requireIncident(id)
	if err != nil {
		return err
	}
	current := inc.Versions[inc.CurrentVersion]

	if !current.Sealed {
		ev, ok := current.Evidence[evidenceID]
		if !ok || ev.Deleted {
			return s.historicalEvidenceGuard(inc, evidenceID)
		}
		now := s.clock.Now()
		ev.Deleted = true
		ev.DeletedAt = &now
		if item, ok := findItem(current, ev.GateItemID); ok && item.EvidenceID == evidenceID {
			item.EvidenceID = ""
			item.Proven = false
		}
		return nil
	}

	// 已关闭：只能通过关键证据删除触发强制回退。
	item, _, ok := s.findKeyBinding(current, evidenceID)
	if !ok {
		if _, exists := current.Evidence[evidenceID]; exists {
			return fmt.Errorf("%w：已封存证据仅作查看，非关键证据不触发关闭失效", ErrVersionSealed)
		}
		return s.historicalEvidenceGuard(inc, evidenceID)
	}

	// 关键证据删除：关闭状态必须失效，生成新处理版本。
	next := s.spawnRollbackVersion(inc, current, s.clock.Now())
	nextEv := next.Evidence[evidenceID]
	t := s.clock.Now()
	nextEv.Deleted = true
	nextEv.DeletedAt = &t
	nextItem, _ := findItem(next, item.ID)
	nextItem.EvidenceID = ""
	nextItem.Proven = false
	inc.CurrentVersion = next.Version
	inc.Status = StatusPendingReview
	return nil
}

// findKeyBinding 判断证据是否为当前封存版本中某个关键门槛项的绑定证据。
func (s *Service) findKeyBinding(v *Version, evidenceID string) (*GateItem, *Evidence, bool) {
	ev, ok := v.Evidence[evidenceID]
	if !ok || ev.Deleted {
		return nil, nil, false
	}
	for _, items := range v.Gates {
		for _, item := range items {
			if item.Key && item.EvidenceID == evidenceID {
				return item, ev, true
			}
		}
	}
	return nil, nil, false
}

// historicalEvidenceGuard 识别对已封存历史版本证据的删除意图并明确拒绝。
func (s *Service) historicalEvidenceGuard(inc *Incident, evidenceID string) error {
	for vNum, v := range inc.Versions {
		if vNum == inc.CurrentVersion {
			continue
		}
		if ev, ok := v.Evidence[evidenceID]; ok && !ev.Deleted {
			return fmt.Errorf("%w：证据 %s 属于历史版本 %d，仅作查看",
				ErrVersionSealed, evidenceID, vNum)
		}
		if v.Snapshot != nil {
			for _, ev := range v.Snapshot.Evidences {
				if ev.ID == evidenceID {
					return fmt.Errorf("%w：证据 %s 已封存于版本 %d 快照，仅作查看",
						ErrVersionSealed, evidenceID, vNum)
				}
			}
		}
	}
	return fmt.Errorf("%w：%s", ErrEvidenceNotFound, evidenceID)
}

// spawnRollbackVersion 基于已封存版本派生回退用的新处理版本。
func (s *Service) spawnRollbackVersion(inc *Incident, sealed *Version, now time.Time) *Version {
	live := map[string]*Evidence{}
	for evID, ev := range sealed.Evidence {
		if !ev.Deleted {
			live[evID] = cloneEvidence(ev)
		}
	}
	nv := s.newVersion(cloneGates(sealed.Gates), live, now)
	nv.Version = inc.CurrentVersion + 1
	for _, items := range nv.Gates {
		for _, item := range items {
			item.Proven = s.evaluateItem(item, nv.Evidence)
		}
	}
	inc.Versions[nv.Version] = nv
	return nv
}

// Close 关闭事件：逐项证明四阶段门槛全部满足后才允许封存。
func (s *Service) Close(id, closedBy, reason string) (*VersionSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	inc, err := s.requireIncident(id)
	if err != nil {
		return nil, err
	}
	if inc.Status == StatusClosed {
		return nil, ErrAlreadyClosed
	}
	v, err := s.currentWorkingVersion(inc)
	if err != nil {
		return nil, err
	}

	unmet := make([]UnmetItem, 0)
	for _, stage := range Stages() {
		for _, item := range v.Gates[stage] {
			item.Proven = s.evaluateItem(item, v.Evidence)
			if !item.Proven {
				unmet = append(unmet, UnmetItem{Stage: stage, Item: *item})
			}
		}
	}
	if len(unmet) > 0 {
		return nil, gateBlocked(unmet)
	}

	snap := s.buildSnapshot(v, closedBy, reason)
	now := s.clock.Now()
	v.Sealed = true
	v.ClosedAt = &now
	v.ClosedBy = closedBy
	v.CloseReason = reason
	v.Snapshot = snap
	inc.Status = StatusClosed
	return cloneSnapshot(snap), nil
}

func (s *Service) buildSnapshot(v *Version, closedBy, reason string) *VersionSnapshot {
	now := s.clock.Now()
	gates := map[Stage][]GateSnapshot{}
	for _, stage := range Stages() {
		snaps := make([]GateSnapshot, 0, len(v.Gates[stage]))
		for _, item := range v.Gates[stage] {
			gs := GateSnapshot{Item: *item}
			if item.EvidenceID != "" {
				gs.Evidence = cloneEvidence(v.Evidence[item.EvidenceID])
			}
			snaps = append(snaps, gs)
		}
		gates[stage] = snaps
	}
	evidences := make([]Evidence, 0, len(v.Evidence))
	for _, ev := range v.Evidence {
		if !ev.Deleted {
			evidences = append(evidences, *cloneEvidence(ev))
		}
	}
	return &VersionSnapshot{
		Version: v.Version, ClosedAt: now, ClosedBy: closedBy,
		CloseReason: reason, Gates: gates, Evidences: evidences,
	}
}

// GetCloseRecord 回看指定版本的关闭记录（含已封存的旧版本）。
func (s *Service) GetCloseRecord(id string, version int) (*CloseRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inc, err := s.requireIncident(id)
	if err != nil {
		return nil, err
	}
	v, ok := inc.Versions[version]
	if !ok {
		return nil, fmt.Errorf("版本 %d 不存在", version)
	}
	if v.ClosedAt == nil {
		return nil, fmt.Errorf("版本 %d 尚未关闭，无关闭记录", version)
	}
	return &CloseRecord{
		Version: v.Version, ClosedAt: *v.ClosedAt,
		ClosedBy: v.ClosedBy, Reason: v.CloseReason,
	}, nil
}
