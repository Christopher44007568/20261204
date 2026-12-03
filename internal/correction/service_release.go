package correction

import "sort"

// GenerateRelease builds one independent package per channel. Any unresolved
// conflict blocks the whole operation: a release package can only be created
// after the conflict is explicitly merged.
func (svc *Service) GenerateRelease(entry string) ([]ReleasePackage, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	for _, cf := range svc.store.conflicts {
		if !cf.Resolved {
			return nil, conflictError("段落 %s 存在 %d 个待发布更正的冲突，必须先显式合并",
				cf.ParagraphID, len(cf.CorrectionIDs))
		}
	}

	var pending []Correction
	for _, c := range svc.store.corrections {
		if c.Status == StatusPending {
			pending = append(pending, c)
		}
	}
	if len(pending) == 0 {
		return nil, badRequest("没有可发布的待发布更正")
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].ID < pending[j].ID })

	byChannel := map[string][]ReleaseItem{}
	var channelOrder []string
	for _, c := range pending {
		item := ReleaseItem{
			CorrectionID: c.ID,
			EditionID:    c.EditionID,
			ParagraphID:  c.ParagraphID,
			ErrorType:    c.ErrorType,
			CorrectText:  c.CorrectText,
			Plan:         c.Plan,
			Revision:     c.Revision,
		}
		for _, chID := range c.ChannelIDs {
			if _, ok := byChannel[chID]; !ok {
				channelOrder = append(channelOrder, chID)
			}
			byChannel[chID] = append(byChannel[chID], item)
		}
	}
	sort.Strings(channelOrder)

	now := nowUTC()
	created := make([]ReleasePackage, 0, len(channelOrder))
	for _, chID := range channelOrder {
		items := byChannel[chID]
		sort.Slice(items, func(i, j int) bool { return items[i].CorrectionID < items[j].CorrectionID })
		pkg := ReleasePackage{
			ID:          svc.store.nextID("rel"),
			ChannelID:   chID,
			GeneratedAt: now,
			Items:       items,
		}
		svc.store.releases = append(svc.store.releases, pkg)
		created = append(created, pkg)
		svc.store.appendLog(entry, "generate-release", pkg.ID, "渠道 "+chID+" 条目 "+itoa(len(items)))

		ids := map[string]bool{}
		for _, item := range items {
			ids[item.CorrectionID] = true
		}
		for id := range ids {
			c := svc.store.corrections[id]
			c.Status = StatusPublished
			c.Revision++
			c.UpdatedAt = now
			c.History = append(c.History, HistoryEntry{
				At: now, Action: "publish",
				Detail: "随发布包 " + pkg.ID + " 发布", Revision: c.Revision,
			})
			svc.store.corrections[id] = c
			delete(svc.store.drafts, draftKey("correction", id))
		}
	}
	return created, nil
}

// NewCorrectionOnPublished enforces append-only history: a published
// paragraph gets a fresh pending correction instead of editing old records.
func (svc *Service) NewCorrectionOnPublished(publishedID string, in CorrectionInput, entry string) (Correction, error) {
	svc.store.mu.Lock()

	existing, ok := svc.store.corrections[publishedID]
	svc.store.mu.Unlock()
	if !ok {
		return Correction{}, notFound("已发布更正不存在: %q", publishedID)
	}
	if existing.Status != StatusPublished {
		return Correction{}, conflictError("仅已发布记录需要追加新更正，当前状态 %s", existing.Status)
	}
	in.EditionID = existing.EditionID
	in.ParagraphID = existing.ParagraphID
	return svc.CreateCorrection(in, entry)
}
