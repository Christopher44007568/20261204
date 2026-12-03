package correction

import "strings"

// CreateCheckpoint takes a deep-copy snapshot of the full state, including
// staged drafts with their owning objects.
func (svc *Service) CreateCheckpoint(label, entry string) (Checkpoint, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	label = strings.TrimSpace(label)
	if label == "" {
		return Checkpoint{}, badRequest("检查点标签不能为空")
	}
	if len([]rune(label)) > maxLabel {
		return Checkpoint{}, badRequest("检查点标签不能超过 %d 字", maxLabel)
	}

	cp := Checkpoint{
		ID:          svc.store.nextID("cp"),
		Label:       label,
		CreatedAt:   nowUTC(),
		Corrections: cloneCorrections(svc.store.corrections),
		Conflicts:   cloneConflicts(svc.store.conflicts),
		Releases:    cloneReleases(svc.store.releases),
		Drafts:      cloneDrafts(svc.store.drafts),
		Log:         cloneLog(svc.store.log),
		Counter:     svc.store.counter,
	}
	svc.store.checkpoints[cp.ID] = &cp
	svc.store.appendLog(entry, "create-checkpoint", cp.ID, label)
	return cp, nil
}

// ListCheckpoints returns checkpoint metadata.
func (svc *Service) ListCheckpoints() ([]Checkpoint, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	out := make([]Checkpoint, 0, len(svc.store.checkpoints))
	for _, cp := range svc.store.checkpoints {
		out = append(out, Checkpoint{ID: cp.ID, Label: cp.Label, CreatedAt: cp.CreatedAt})
	}
	return out, nil
}

// RollbackCheckpoint restores the application state. Staged drafts are
// restored keyed by their owning object so each draft returns to the
// correction (or new-correction form) it belonged to.
func (svc *Service) RollbackCheckpoint(id, entry string) (map[string]any, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	cp, ok := svc.store.checkpoints[id]
	if !ok {
		return nil, notFound("检查点不存在: %q", id)
	}
	svc.store.corrections = cloneCorrections(cp.Corrections)
	svc.store.conflicts = cloneConflicts(cp.Conflicts)
	svc.store.releases = cloneReleases(cp.Releases)
	svc.store.drafts = map[string]Draft{}
	for _, d := range cloneDraftsMap(cp.Drafts) {
		svc.store.drafts[draftKey(d.OwnerType, d.OwnerID)] = d
	}
	svc.store.log = cloneLog(cp.Log)
	svc.store.counter = cp.Counter
	svc.store.appendLog(entry, "rollback-checkpoint", cp.ID, cp.Label)

	return map[string]any{
		"restoredCheckpoint": cp.ID,
		"corrections":        len(svc.store.corrections),
		"conflicts":          len(svc.store.conflicts),
		"releases":           len(svc.store.releases),
		"drafts":             len(svc.store.drafts),
	}, nil
}

func cloneCorrections(src map[string]Correction) map[string]Correction {
	out := make(map[string]Correction, len(src))
	for k, v := range src {
		v.ChannelIDs = append([]string(nil), v.ChannelIDs...)
		v.History = append([]HistoryEntry(nil), v.History...)
		out[k] = v
	}
	return out
}

func cloneConflicts(src map[string]Conflict) map[string]Conflict {
	out := make(map[string]Conflict, len(src))
	for k, v := range src {
		v.CorrectionIDs = append([]string(nil), v.CorrectionIDs...)
		out[k] = v
	}
	return out
}

func cloneReleases(src []ReleasePackage) []ReleasePackage {
	out := make([]ReleasePackage, len(src))
	for i, r := range src {
		r.Items = append([]ReleaseItem(nil), r.Items...)
		out[i] = r
	}
	return out
}

func cloneDrafts(src map[string]Draft) []Draft {
	out := make([]Draft, 0, len(src))
	for _, d := range src {
		d.ChannelIDs = append([]string(nil), d.ChannelIDs...)
		out = append(out, d)
	}
	return out
}

func cloneDraftsMap(src []Draft) []Draft {
	out := make([]Draft, len(src))
	for i, d := range src {
		d.ChannelIDs = append([]string(nil), d.ChannelIDs...)
		out[i] = d
	}
	return out
}

func cloneLog(src []OperationLog) []OperationLog {
	out := make([]OperationLog, len(src))
	copy(out, src)
	return out
}
