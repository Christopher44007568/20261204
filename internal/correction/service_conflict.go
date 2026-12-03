package correction

import (
	"sort"
	"strings"
)

// registerConflictLocked opens (or extends) a conflict when at least two
// pending corrections target the same paragraph.
func (svc *Service) registerConflictLocked(editionID, paragraphID, entry string) {
	pending := svc.pendingOnParagraphLocked(editionID, paragraphID)
	if len(pending) < 2 {
		return
	}
	key := conflictKey(editionID, paragraphID)
	if cf, ok := svc.store.conflicts[key]; ok && !cf.Resolved {
		if !sameStringSet(cf.CorrectionIDs, pending) {
			cf.CorrectionIDs = pending
			svc.store.conflicts[key] = cf
			svc.store.appendLog(entry, "conflict-updated", cf.ID, key)
		}
		return
	}
	cf := Conflict{
		ID:            svc.store.nextID("cf"),
		EditionID:     editionID,
		ParagraphID:   paragraphID,
		CorrectionIDs: pending,
		CreatedAt:     nowUTC(),
	}
	svc.store.conflicts[key] = cf
	svc.store.appendLog(entry, "conflict-opened", cf.ID, key)
}

// rebuildConflictsLocked recomputes every open conflict after updates or
// withdrawals. An existing conflict keeps its stable ID; resolved conflicts
// stay as historical evidence and a new conflict on the same paragraph opens
// a fresh record instead of reviving history.
func (svc *Service) rebuildConflictsLocked(entry string) {
	groups := map[string][]string{}
	for _, c := range svc.store.corrections {
		if c.Status != StatusPending {
			continue
		}
		key := conflictKey(c.EditionID, c.ParagraphID)
		groups[key] = append(groups[key], c.ID)
	}
	for key, ids := range groups {
		sort.Strings(ids)
		cf, exists := svc.store.conflicts[key]
		if len(ids) < 2 {
			if exists && !cf.Resolved {
				delete(svc.store.conflicts, key)
				svc.store.appendLog(entry, "conflict-closed", cf.ID, key)
			}
			continue
		}
		if !exists || cf.Resolved {
			cfNew := Conflict{
				ID:            svc.store.nextID("cf"),
				EditionID:     cfEdition(key),
				ParagraphID:   cfParagraph(key),
				CorrectionIDs: ids,
				CreatedAt:     nowUTC(),
			}
			svc.store.conflicts[key] = cfNew
			svc.store.appendLog(entry, "conflict-opened", cfNew.ID, key)
			continue
		}
		if !sameStringSet(cf.CorrectionIDs, ids) {
			cf.CorrectionIDs = ids
			svc.store.conflicts[key] = cf
			svc.store.appendLog(entry, "conflict-updated", cf.ID, key)
		}
	}
	for key, cf := range svc.store.conflicts {
		if cf.Resolved {
			continue
		}
		if _, ok := groups[key]; !ok {
			delete(svc.store.conflicts, key)
			svc.store.appendLog(entry, "conflict-closed", cf.ID, key)
		}
	}
}

type MergeInput struct {
	ConflictID  string    `json:"conflictId"`
	KeepID      string    `json:"keepId"`
	ChannelIDs  []string  `json:"channelIds"`
	ErrorType   ErrorType `json:"errorType"`
	CorrectText string    `json:"correctText"`
	Plan        string    `json:"plan"`
}

// MergeConflict requires an explicit merge decision. The kept correction
// becomes the single merged result; the others are marked merged (kept as
// read-only history) and the conflict is resolved.
func (svc *Service) MergeConflict(in MergeInput, entry string) (Correction, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	cf, ok := svc.findConflictByIDLocked(strings.TrimSpace(in.ConflictID))
	if !ok {
		return Correction{}, notFound("冲突不存在: %q", in.ConflictID)
	}
	if cf.Resolved {
		return Correction{}, conflictError("冲突 %s 已合并，不能重复处理", cf.ID)
	}
	keep, ok := svc.store.corrections[in.KeepID]
	if !ok {
		return Correction{}, notFound("保留的更正不存在: %q", in.KeepID)
	}
	if !containsString(cf.CorrectionIDs, keep.ID) || keep.Status != StatusPending {
		return Correction{}, badRequest("保留更正必须是该冲突中的待发布记录")
	}
	in.CorrectText = strings.TrimSpace(in.CorrectText)
	in.Plan = strings.TrimSpace(in.Plan)
	if err := svc.validateSelection(cf.EditionID, cf.ParagraphID, in.ChannelIDs); err != nil {
		return Correction{}, err
	}
	if err := svc.validateContent(in.ErrorType, in.CorrectText, in.Plan); err != nil {
		return Correction{}, err
	}

	now := nowUTC()
	keep.ChannelIDs = append([]string(nil), in.ChannelIDs...)
	keep.ErrorType = in.ErrorType
	keep.CorrectText = in.CorrectText
	keep.Plan = in.Plan
	keep.Revision++
	keep.UpdatedAt = now
	keep.History = append(keep.History, HistoryEntry{
		At: now, Action: "merge-keep",
		Detail: "显式合并冲突 " + cf.ID + " 后保留", Revision: keep.Revision,
	})
	svc.store.corrections[keep.ID] = keep

	for _, id := range cf.CorrectionIDs {
		if id == keep.ID {
			continue
		}
		other := svc.store.corrections[id]
		other.Status = StatusMerged
		other.Revision++
		other.UpdatedAt = now
		other.History = append(other.History, HistoryEntry{
			At: now, Action: "merged-away",
			Detail: "合并入 " + keep.ID, Revision: other.Revision,
		})
		svc.store.corrections[id] = other
	}
	cf.Resolved = true
	cf.MergedInto = keep.ID
	cf.CorrectionIDs = append([]string(nil), cf.CorrectionIDs...)
	cf.ResolvedAt = &now
	key := conflictKey(cf.EditionID, cf.ParagraphID)
	svc.store.conflicts[key] = cf
	svc.store.appendLog(entry, "merge-conflict", cf.ID, "保留 "+keep.ID)
	return keep, nil
}

func (svc *Service) findConflictByIDLocked(id string) (Conflict, bool) {
	for _, cf := range svc.store.conflicts {
		if cf.ID == id {
			return cf, true
		}
	}
	return Conflict{}, false
}

// OpenConflicts reports whether any unresolved conflict blocks a release.
func (svc *Service) OpenConflicts() []Conflict {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	var out []Conflict
	for _, cf := range svc.store.conflicts {
		if !cf.Resolved {
			out = append(out, cf)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (svc *Service) pendingOnParagraphLocked(editionID, paragraphID string) []string {
	var ids []string
	for _, c := range svc.store.corrections {
		if c.Status == StatusPending && c.EditionID == editionID && c.ParagraphID == paragraphID {
			ids = append(ids, c.ID)
		}
	}
	sort.Strings(ids)
	return ids
}

func conflictKey(editionID, paragraphID string) string { return editionID + "::" + paragraphID }
func cfEdition(key string) string {
	for i := 0; i < len(key); i++ {
		if key[i] == ':' && i+1 < len(key) && key[i+1] == ':' {
			return key[:i]
		}
	}
	return ""
}
func cfParagraph(key string) string {
	for i := 0; i+1 < len(key); i++ {
		if key[i] == ':' && key[i+1] == ':' {
			return key[i+2:]
		}
	}
	return ""
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[string]int{}
	for _, v := range a {
		set[v]++
	}
	for _, v := range b {
		set[v]--
		if set[v] < 0 {
			return false
		}
	}
	return true
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}
