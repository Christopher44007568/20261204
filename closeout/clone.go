package closeout

// cloneSnapshot 返回快照的完整深拷贝，确保外部拿到的对象无法
// 反向改写内部封存数据（任何新版本都不能覆盖旧快照）。
func cloneSnapshot(src *VersionSnapshot) *VersionSnapshot {
	if src == nil {
		return nil
	}
	dst := &VersionSnapshot{
		Version: src.Version, ClosedAt: src.ClosedAt,
		ClosedBy: src.ClosedBy, CloseReason: src.CloseReason,
		Gates:     map[Stage][]GateSnapshot{},
		Evidences: make([]Evidence, 0, len(src.Evidences)),
	}
	for stage, snaps := range src.Gates {
		copied := make([]GateSnapshot, len(snaps))
		for i, gs := range snaps {
			copied[i] = GateSnapshot{Item: gs.Item, Evidence: cloneEvidence(gs.Evidence)}
		}
		dst.Gates[stage] = copied
	}
	for _, ev := range src.Evidences {
		dst.Evidences = append(dst.Evidences, *cloneEvidence(&ev))
	}
	return dst
}

// cloneVersion 返回版本深拷贝；已封存版本连同快照一起复制。
func (s *Service) cloneVersion(v *Version) *Version {
	dst := &Version{
		Version: v.Version, Sealed: v.Sealed, OpenedAt: v.OpenedAt,
		ClosedBy: v.ClosedBy, CloseReason: v.CloseReason,
		Gates: cloneGates(v.Gates), Evidence: cloneEvidenceMap(v.Evidence),
		Snapshot: cloneSnapshot(v.Snapshot),
	}
	if v.ClosedAt != nil {
		t := *v.ClosedAt
		dst.ClosedAt = &t
	}
	return dst
}

// cloneIncident 返回事件及其全部版本的深拷贝。
func (s *Service) cloneIncident(inc *Incident) *Incident {
	dst := &Incident{
		ID: inc.ID, Title: inc.Title, Status: inc.Status,
		CurrentVersion: inc.CurrentVersion, SourceDeleted: inc.SourceDeleted,
		CreatedAt: inc.CreatedAt,
		Versions:  map[int]*Version{},
	}
	for num, v := range inc.Versions {
		dst.Versions[num] = s.cloneVersion(v)
	}
	return dst
}
