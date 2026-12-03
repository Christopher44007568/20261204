package pub

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
)

// BlobStore persists uploaded file bytes outside the JSON document.
type BlobStore interface {
	Put(caseID, slotID string, version int, fileName string, data []byte) (string, error)
	Delete(paths []string) error
}

// View is the API representation of a case plus its computed checklist.
type View struct {
	*Case
	Checklist   *Checklist        `json:"checklist"`
	Consistency ConsistencyReport `json:"consistency"`
}

// NewView builds a View for a case.
func NewView(c *Case, cat *Catalog) *View {
	return &View{Case: cloneCase(c), Checklist: Evaluate(c, cat), Consistency: Consistency(c, cat)}
}

func bumpRevision(c *Case) { c.Revision++ }

// ApplySetArticleType changes the selected article type. Attachments whose
// slots are no longer part of the type are moved (versions preserved) into
// the pending zone instead of being deleted or hidden.
func ApplySetArticleType(c *Case, cat *Catalog, newType string, requestID string) error {
	if c.Status == "submitted" {
		return apiError(409, "CASE_SUBMITTED", "受理单已提交，不能修改文章类型")
	}
	if newType != "" {
		if _, ok := cat.Type(newType); !ok {
			return apiError(400, "UNKNOWN_ARTICLE_TYPE", "未知文章类型: %s", newType)
		}
	}
	if c.ArticleType == newType {
		return nil
	}
	oldType := c.ArticleType
	oldLabel := "未选择"
	if ot, ok := cat.Type(oldType); ok {
		oldLabel = ot.Label
	}
	newLabel := "未选择文章类型"
	allowed := map[string]bool{}
	if nt, ok := cat.Type(newType); ok {
		newLabel = nt.Label
		for _, sr := range nt.Slots {
			allowed[sr.SlotID] = true
		}
	}

	moved := []string{}
	for slotID, sa := range c.Attachments {
		if allowed[slotID] {
			continue
		}
		sd, _ := cat.Slot(slotID)
		c.PendingSeq++
		reason := "type_changed"
		if newType == "" {
			reason = "type_cleared"
		}
		item := &PendingItem{
			ID:            fmt.Sprintf("pend-%d", c.PendingSeq),
			SlotID:        slotID,
			SlotLabel:     sd.Label,
			FromType:      oldType,
			FromTypeLabel: oldLabel,
			Reason:        reason,
			Versions:      append([]AttachmentVersion{}, sa.Versions...),
			CreatedAt:     Stamp(),
		}
		c.Pending = append(c.Pending, item)
		moved = append(moved, fmt.Sprintf("%s(%d versions)", slotID, len(sa.Versions)))
		delete(c.Attachments, slotID)
	}
	c.ArticleType = newType
	bumpRevision(c)
	if len(moved) > 0 {
		addEvent(c, "type.changed",
			fmt.Sprintf("文章类型 %s → %s；不可用附件进入待处理区: %s", oldLabel, newLabel, strings.Join(moved, "、")),
			requestID)
	} else {
		addEvent(c, "type.changed", fmt.Sprintf("文章类型切换为 %s", newLabel), requestID)
	}
	return nil
}

// ApplyAddAttachment appends a new immutable version to a slot. The slot must
// belong to the current article type, so hidden fields can never receive
// uploads and uploaded bytes are never silently dropped.
func ApplyAddAttachment(c *Case, cat *Catalog, blobs BlobStore, slotID, fileName, mime string, content []byte, note, by, requestID string) (*AttachmentVersion, error) {
	if c.Status == "submitted" {
		return nil, apiError(409, "CASE_SUBMITTED", "受理单已提交，不能补充附件")
	}
	t, ok := cat.Type(c.ArticleType)
	if !ok {
		return nil, apiError(400, "NO_ARTICLE_TYPE", "请先选择文章类型")
	}
	sr, ok := t.SlotReq(slotID)
	if !ok {
		return nil, apiError(400, "SLOT_NOT_APPLICABLE", "附件槽位 %s 不属于当前文章类型", slotID)
	}
	sd, _ := cat.Slot(slotID)
	if sd.MaxMB > 0 && int64(len(content)) > int64(sd.MaxMB)*1024*1024 {
		return nil, apiError(413, "FILE_TOO_LARGE", "%s 超过 %dMB 上限", sd.Label, sd.MaxMB)
	}
	if err := checkExtension(fileName, sd.Accept); err != nil {
		return nil, err
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = fmt.Sprintf("%s-%d.bin", slotID, 1)
	}

	sa := c.Attachments[slotID]
	if sa == nil {
		sa = &SlotAttachments{SlotID: slotID, Versions: []AttachmentVersion{}}
		c.Attachments[slotID] = sa
	}
	versionNo := len(sa.Versions) + 1
	seq := nextSeq(c)
	sum := sha256.Sum256(content)
	relPath := ""
	if blobs != nil {
		p, err := blobs.Put(c.ID, slotID, versionNo, filepath.Base(fileName), content)
		if err != nil {
			return nil, apiError(500, "BLOB_WRITE_FAILED", "附件保存失败: %v", err)
		}
		relPath = p
	}
	ver := AttachmentVersion{
		Version: versionNo, Seq: seq, FileName: filepath.Base(fileName),
		Size: int64(len(content)), MIME: mime, SHA256: hex.EncodeToString(sum[:]),
		BlobPath: relPath, UploadedAt: Stamp(), UploadedBy: firstNonEmpty(by, "申请人"), Note: note,
	}
	sa.Versions = append(sa.Versions, ver)
	sa.CurrentVersion = versionNo
	bumpRevision(c)
	addEvent(c, "attachment.uploaded",
		fmt.Sprintf("上传 %s v%d（%s，%d 字节）", sd.Label, versionNo, ver.FileName, ver.Size), requestID)
	_ = sr
	return &ver, nil
}

func checkExtension(fileName, accept string) error {
	if accept == "" || strings.Contains(accept, "*") {
		return nil
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(fileName), "."))
	if ext == "" {
		return apiError(400, "BAD_FILE_TYPE", "文件缺少扩展名，无法校验类型")
	}
	for _, allowed := range strings.Split(accept, ",") {
		a := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(allowed, ".")))
		if a == ext {
			return nil
		}
	}
	return apiError(400, "BAD_FILE_TYPE", "文件 .%s 不在允许范围（%s）", ext, accept)
}

// ApplyConfirmDeclaration records a declaration confirmation. Early
// confirmation (before dependent attachments exist) is allowed; the supplement
// step later reopens exactly the declarations whose dependencies were
// supplemented after this confirmation.
func ApplyConfirmDeclaration(c *Case, cat *Catalog, declID, by, requestID string) error {
	if c.Status == "submitted" {
		return apiError(409, "CASE_SUBMITTED", "受理单已提交，不能修改声明")
	}
	t, ok := cat.Type(c.ArticleType)
	if !ok {
		return apiError(400, "NO_ARTICLE_TYPE", "请先选择文章类型")
	}
	if _, ok := t.Decl(declID); !ok {
		return apiError(400, "DECL_NOT_APPLICABLE", "声明 %s 不属于当前文章类型", declID)
	}
	ds := declarationState(c, declID)
	if ds.State == "confirmed" {
		return nil
	}
	seq := nextSeq(c)
	ds.State = "confirmed"
	ds.ConfirmedSeq = seq
	ds.ConfirmedAt = Stamp()
	ds.ConfirmedBy = firstNonEmpty(by, "申请人")
	ds.ReopenReason = ""
	ds.History = append(ds.History, DeclHistoryEntry{
		Seq: seq, At: ds.ConfirmedAt, Kind: "confirm", By: ds.ConfirmedBy,
	})
	bumpRevision(c)
	addEvent(c, "declaration.confirmed", fmt.Sprintf("确认声明 %s", declID), requestID)
	return nil
}

// ApplySubmitSupplements runs the supplement round: only confirmed declarations
// that depend on attachment slots whose newest version arrived after the
// declaration was confirmed are reopened. All other confirmed declarations
// stay as they are; every uploaded version is retained.
func ApplySubmitSupplements(c *Case, cat *Catalog, requestID, note string) (*SupplementRound, error) {
	if c.Status == "submitted" {
		return nil, apiError(409, "CASE_SUBMITTED", "受理单已提交")
	}
	t, ok := cat.Type(c.ArticleType)
	if !ok {
		return nil, apiError(400, "NO_ARTICLE_TYPE", "请先选择文章类型")
	}
	var cutoff int64
	if len(c.Rounds) > 0 {
		cutoff = c.Rounds[len(c.Rounds)-1].CutoffSeq
	}
	addedSlots := []string{}
	for _, sr := range t.Slots {
		if seq, present := latestVersionSeq(c, sr.SlotID); present && seq > cutoff {
			addedSlots = append(addedSlots, sr.SlotID)
		}
	}
	reopened := []string{}
	kept := []string{}
	for _, dd := range t.Declarations {
		ds := c.Declarations[dd.ID]
		if ds == nil || ds.State != "confirmed" {
			continue
		}
		needsReopen := false
		newDeps := []string{}
		for _, dep := range dd.DependsOn {
			seq, present := latestVersionSeq(c, dep)
			if present && seq > ds.ConfirmedSeq {
				needsReopen = true
				newDeps = append(newDeps, dep)
			}
		}
		if !needsReopen {
			kept = append(kept, dd.ID)
			continue
		}
		seq := nextSeq(c)
		ds.State = "reopened"
		ds.ReopenCount++
		label := dd.Label
		ds.ReopenReason = fmt.Sprintf("补充材料更新了依赖附件 %s，声明需重新确认", strings.Join(newDeps, "、"))
		ds.History = append(ds.History, DeclHistoryEntry{
			Seq: seq, At: Stamp(), Kind: "reopen", Note: ds.ReopenReason,
		})
		reopened = append(reopened, dd.ID)
		_ = label
	}
	seq := nextSeq(c)
	round := SupplementRound{
		Round: len(c.Rounds) + 1, At: Stamp(), RequestID: requestID, Note: note,
		CutoffSeq: seq, AddedSlots: addedSlots, Reopened: reopened, Kept: kept,
	}
	c.Rounds = append(c.Rounds, round)
	bumpRevision(c)
	addEvent(c, "supplement.submitted",
		fmt.Sprintf("第 %d 轮补充材料已提交；重开声明: %s；保持确认: %s",
			round.Round, orJoin(reopened, "无"), orJoin(kept, "无")), requestID)
	return &round, nil
}

// ApplyGenerateRequestList (re)generates the supplement request list from the
// current checklist and persists it as a numbered document.
func ApplyGenerateRequestList(c *Case, cat *Catalog, requestID string) (*RequestList, error) {
	cl := Evaluate(c, cat)
	items := []RequestListItem{}
	for _, m := range cl.Missing {
		reason := m.Detail
		items = append(items, RequestListItem{
			Key: m.Key, Kind: m.Kind, ID: m.ID, Label: m.Label,
			Required: m.Required, Reason: reason, TestID: m.TestID,
		})
	}
	list := RequestList{
		No: len(c.RequestLists) + 1, GeneratedAt: Stamp(), RequestID: requestID,
		ArticleType: c.ArticleType, Items: items,
	}
	list.Text = renderRequestText(c, cat, cl, list)
	c.RequestLists = append(c.RequestLists, list)
	bumpRevision(c)
	addEvent(c, "request_list.generated", fmt.Sprintf("生成第 %d 版补充材料请求清单（%d 项）", list.No, len(items)), requestID)
	return &list, nil
}

func renderRequestText(c *Case, cat *Catalog, cl *Checklist, list RequestList) string {
	var b strings.Builder
	typeLabel := cl.TypeLabel
	b.WriteString(fmt.Sprintf("出版物投稿受理 · 补充材料请求清单（第 %d 版）\n", list.No))
	b.WriteString(fmt.Sprintf("受理单号：%s　文章类型：%s\n", c.ID, typeLabel))
	b.WriteString(fmt.Sprintf("生成时间：%s\n", list.GeneratedAt))
	if len(list.Items) == 0 {
		b.WriteString("当前无缺项，材料与声明已齐备，可提交受理。\n")
		return b.String()
	}
	b.WriteString(fmt.Sprintf("共 %d 项待补充/待确认：\n", len(list.Items)))
	for i, it := range list.Items {
		kind := "附件"
		if it.Kind == "declaration" {
			kind = "声明"
		}
		req := "必需"
		if !it.Required {
			req = "可选"
		}
		b.WriteString(fmt.Sprintf("%d. [%s·%s] %s —— %s\n", i+1, kind, req, it.Label, it.Reason))
	}
	return b.String()
}

// ApplyRequestPendingCleanup marks a pending item as awaiting explicit user
// confirmation. It never deletes anything by itself.
func ApplyRequestPendingCleanup(c *Case, pendingID string) (*PendingItem, error) {
	p := findPending(c, pendingID)
	if p == nil {
		return nil, apiError(404, "PENDING_NOT_FOUND", "待处理项不存在: %s", pendingID)
	}
	if p.ResolveAction != "" {
		return nil, apiError(409, "PENDING_RESOLVED", "该待处理项已处理: %s", p.ResolveAction)
	}
	p.CleanupRequested = true
	bumpRevision(c)
	addEvent(c, "pending.cleanup_requested", fmt.Sprintf("用户请求清理待处理附件 %s（%s），等待二次确认", p.ID, p.SlotLabel), "")
	return p, nil
}

// ApplyConfirmPendingCleanup performs the actual cleanup after explicit
// confirmation. It returns the blob paths the store should remove.
func ApplyConfirmPendingCleanup(c *Case, pendingID, requestID string) (*PendingItem, []string, error) {
	p := findPending(c, pendingID)
	if p == nil {
		return nil, nil, apiError(404, "PENDING_NOT_FOUND", "待处理项不存在: %s", pendingID)
	}
	if p.ResolveAction != "" {
		return nil, nil, apiError(409, "PENDING_RESOLVED", "该待处理项已处理")
	}
	if !p.CleanupRequested {
		// The client must first surface the confirmation step; a direct
		// confirm without a request is still an explicit confirmation in the
		// API contract, but we require the two-step flag for UI flow safety.
		return nil, nil, apiError(409, "CONFIRMATION_REQUIRED", "清理不可用附件前必须经过用户确认")
	}
	p.CleanupConfirmed = true
	p.CleanedAt = Stamp()
	p.ResolvedAt = p.CleanedAt
	p.ResolveAction = "cleaned"
	paths := []string{}
	summaries := []string{}
	for _, v := range p.Versions {
		if v.BlobPath != "" {
			paths = append(paths, v.BlobPath)
		}
		summaries = append(summaries, fmt.Sprintf("v%d(%s,%s)", v.Version, v.FileName, v.SHA256[:12]))
	}
	// Remove from the active pending list; the audit event keeps the trace.
	kept := c.Pending[:0]
	for _, item := range c.Pending {
		if item.ID != p.ID {
			kept = append(kept, item)
		}
	}
	c.Pending = kept
	bumpRevision(c)
	addEvent(c, "pending.cleaned",
		fmt.Sprintf("用户确认清理待处理附件 %s（槽位 %s，版本 %s）；内容已删除并留痕",
			p.ID, p.SlotLabel, strings.Join(summaries, "、")), requestID)
	return p, paths, nil
}

// ApplyRestorePending moves a pending item back into the active attachment
// set when its slot is applicable to the current article type again.
func ApplyRestorePending(c *Case, cat *Catalog, pendingID, requestID string) (*PendingItem, error) {
	p := findPending(c, pendingID)
	if p == nil {
		return nil, apiError(404, "PENDING_NOT_FOUND", "待处理项不存在: %s", pendingID)
	}
	t, ok := cat.Type(c.ArticleType)
	if !ok {
		return nil, apiError(409, "TYPE_NOT_SELECTED", "请先选择与该附件匹配的文章类型后再恢复")
	}
	if _, ok := t.SlotReq(p.SlotID); !ok {
		return nil, apiError(409, "SLOT_NOT_APPLICABLE", "槽位 %s 不属于当前文章类型，无法恢复", p.SlotID)
	}
	sa := c.Attachments[p.SlotID]
	if sa == nil {
		sa = &SlotAttachments{SlotID: p.SlotID, Versions: []AttachmentVersion{}}
		c.Attachments[p.SlotID] = sa
	}
	maxVersion := sa.CurrentVersion
	for _, v := range p.Versions {
		sa.Versions = append(sa.Versions, v)
		if v.Version > maxVersion {
			maxVersion = v.Version
		}
	}
	sa.CurrentVersion = maxVersion
	kept := c.Pending[:0]
	for _, item := range c.Pending {
		if item.ID != p.ID {
			kept = append(kept, item)
		}
	}
	c.Pending = kept
	bumpRevision(c)
	addEvent(c, "pending.restored", fmt.Sprintf("待处理附件 %s（%s）已恢复到当前类型材料集，保留 %d 个版本",
		p.ID, p.SlotLabel, len(p.Versions)), requestID)
	return p, nil
}

// ApplySubmit validates the checklist and consistency and creates the final
// submission whose manifest is exactly the checklist-derived material set.
func ApplySubmit(c *Case, cat *Catalog, by, requestID string) (*Submission, *Checklist, error) {
	if c.Status == "submitted" && c.Submission != nil {
		return c.Submission, Evaluate(c, cat), nil
	}
	cl := Evaluate(c, cat)
	if !cl.Submittable {
		return nil, cl, apiError(409, "CHECKLIST_INCOMPLETE", "清单仍有缺项或待重开声明，不能提交")
	}
	rep := Consistency(c, cat)
	if !rep.OK {
		return nil, cl, apiError(409, "MATERIAL_SET_INCONSISTENT", "清单与最终材料集合不一致: %s", strings.Join(rep.Problems, "; "))
	}
	manifest := BuildManifest(c, cat)
	sub := &Submission{
		ID:          fmt.Sprintf("SUB-%s-%04d", strings.ReplaceAll(c.ID, "PUB-", ""), len(c.RequestLists)+1),
		SubmittedAt: Stamp(), By: firstNonEmpty(by, "申请人"),
		ArticleType: c.ArticleType, Manifest: manifest,
	}
	if len(c.RequestLists) > 0 {
		sub.RequestNo = c.RequestLists[len(c.RequestLists)-1].No
	}
	c.Submission = sub
	c.Status = "submitted"
	bumpRevision(c)
	addEvent(c, "submission.accepted",
		fmt.Sprintf("受理提交成功 %s；最终材料 %d 项，声明 %d 项", sub.ID, len(manifest.Materials), len(manifest.Declarations)),
		requestID)
	return sub, cl, nil
}

func findPending(c *Case, id string) *PendingItem {
	for _, p := range c.Pending {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func orJoin(items []string, empty string) string {
	if len(items) == 0 {
		return empty
	}
	return strings.Join(items, "、")
}
