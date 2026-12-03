package correction

import "strings"

// CreateCorrection submits a new correction. Two pending corrections on the
// same paragraph automatically open a conflict that blocks release.
func (svc *Service) CreateCorrection(in CorrectionInput, entry string) (Correction, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	in.CorrectText = strings.TrimSpace(in.CorrectText)
	in.Plan = strings.TrimSpace(in.Plan)
	if err := svc.validateSelection(in.EditionID, in.ParagraphID, in.ChannelIDs); err != nil {
		return Correction{}, err
	}
	if err := svc.validateContent(in.ErrorType, in.CorrectText, in.Plan); err != nil {
		return Correction{}, err
	}

	id := svc.store.nextID("c")
	now := nowUTC()
	c := Correction{
		ID:           id,
		EditionID:    in.EditionID,
		ParagraphID:  in.ParagraphID,
		ChannelIDs:   append([]string(nil), in.ChannelIDs...),
		ErrorType:    in.ErrorType,
		OriginalText: svc.store.paragraphs[in.ParagraphID].Text,
		CorrectText:  in.CorrectText,
		Plan:         in.Plan,
		Status:       StatusPending,
		Revision:     1,
		CreatedAt:    now,
		UpdatedAt:    now,
		History: []HistoryEntry{{
			At: now, Action: "create", Detail: "创建待发布更正", Revision: 1,
		}},
	}
	svc.store.corrections[id] = c
	svc.store.appendLog(entry, "create-correction", id, "段落 "+c.ParagraphID)
	svc.registerConflictLocked(c.EditionID, c.ParagraphID, entry)
	delete(svc.store.drafts, draftKey("correction", id))
	return c, nil
}

// UpdateCorrection changes content on a pending correction. Published and
// merged records are immutable; published text needs a new correction.
func (svc *Service) UpdateCorrection(id string, in CorrectionInput, entry string) (Correction, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	c, ok := svc.store.corrections[id]
	if !ok {
		return Correction{}, notFound("更正不存在: %q", id)
	}
	if c.Status != StatusPending && c.Status != StatusDraft {
		return Correction{}, conflictError("状态 %s 的更正为只读记录，不能修改", c.Status)
	}
	in.CorrectText = strings.TrimSpace(in.CorrectText)
	in.Plan = strings.TrimSpace(in.Plan)
	if err := svc.validateSelection(in.EditionID, in.ParagraphID, in.ChannelIDs); err != nil {
		return Correction{}, err
	}
	if err := svc.validateContent(in.ErrorType, in.CorrectText, in.Plan); err != nil {
		return Correction{}, err
	}

	now := nowUTC()
	c.EditionID = in.EditionID
	c.ParagraphID = in.ParagraphID
	c.ChannelIDs = append([]string(nil), in.ChannelIDs...)
	c.ErrorType = in.ErrorType
	c.CorrectText = in.CorrectText
	c.Plan = in.Plan
	c.OriginalText = svc.store.paragraphs[in.ParagraphID].Text
	c.Revision++
	c.UpdatedAt = now
	c.History = append(c.History, HistoryEntry{
		At: now, Action: "update",
		Detail: "修订内容 (rev " + itoa(c.Revision) + ")", Revision: c.Revision,
	})
	svc.store.corrections[id] = c
	svc.store.appendLog(entry, "update-correction", id, "修订到 rev "+itoa(c.Revision))
	svc.rebuildConflictsLocked(entry)
	return c, nil
}

// WithdrawCorrection marks one correction withdrawn. Any other correction on
// the same paragraph stays untouched and conflicts are recalculated.
func (svc *Service) WithdrawCorrection(id, reason, entry string) (Correction, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	c, ok := svc.store.corrections[id]
	if !ok {
		return Correction{}, notFound("更正不存在: %q", id)
	}
	if c.Status != StatusPending {
		return Correction{}, conflictError("仅待发布更正可以撤回，当前状态 %s", c.Status)
	}
	now := nowUTC()
	c.Status = StatusWithdrawn
	c.Revision++
	c.UpdatedAt = now
	detail := "用户撤回更正"
	if strings.TrimSpace(reason) != "" {
		detail += "：" + strings.TrimSpace(reason)
	}
	c.History = append(c.History, HistoryEntry{
		At: now, Action: "withdraw", Detail: detail, Revision: c.Revision,
	})
	svc.store.corrections[id] = c
	svc.store.appendLog(entry, "withdraw-correction", id, detail)
	svc.rebuildConflictsLocked(entry)
	return c, nil
}

// SaveDraft upserts staged content. The owning object (type + id) is always
// recorded so checkpoints can restore staged data to its correct owner.
func (svc *Service) SaveDraft(in DraftInput, entry string) (Draft, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	in.OwnerType = strings.TrimSpace(in.OwnerType)
	in.OwnerID = strings.TrimSpace(in.OwnerID)
	if in.OwnerType != "correction" && in.OwnerType != "new-correction" {
		return Draft{}, badRequest("暂存对象类型必须是 correction 或 new-correction")
	}
	if in.OwnerID == "" {
		return Draft{}, badRequest("暂存内容必须记录所属对象 ID")
	}
	if err := svc.validateSelection(in.EditionID, in.ParagraphID, in.ChannelIDs); err != nil {
		return Draft{}, err
	}
	if err := svc.validateContent(in.ErrorType, in.CorrectText, in.Plan); err != nil {
		return Draft{}, err
	}
	if in.OwnerType == "correction" {
		c, ok := svc.store.corrections[in.OwnerID]
		if !ok {
			return Draft{}, notFound("所属更正不存在: %q", in.OwnerID)
		}
		if c.Status == StatusPublished || c.Status == StatusMerged || c.Status == StatusWithdrawn {
			return Draft{}, conflictError("状态 %s 的记录只读，不能暂存修改", c.Status)
		}
	}
	if len([]rune(in.CorrectText)) > maxDraftText {
		return Draft{}, badRequest("暂存文本超过长度上限")
	}

	d := Draft{
		OwnerType:   in.OwnerType,
		OwnerID:     in.OwnerID,
		EditionID:   in.EditionID,
		ParagraphID: in.ParagraphID,
		ChannelIDs:  append([]string(nil), in.ChannelIDs...),
		ErrorType:   in.ErrorType,
		CorrectText: strings.TrimSpace(in.CorrectText),
		Plan:        strings.TrimSpace(in.Plan),
		UpdatedAt:   nowUTC(),
	}
	svc.store.drafts[draftKey(d.OwnerType, d.OwnerID)] = d
	svc.store.appendLog(entry, "save-draft", d.OwnerID, "暂存所属对象 "+d.OwnerType+"/"+d.OwnerID)
	return d, nil
}

func draftKey(ownerType, ownerID string) string { return ownerType + "::" + ownerID }
