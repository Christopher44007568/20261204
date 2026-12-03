package pub

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Stamp is the timestamp source; tests may override it.
var Stamp = func() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// APIError carries an HTTP status and a stable machine-readable code.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

func apiError(status int, code, format string, args ...any) *APIError {
	return &APIError{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// ChecklistItem is one row of the gap check / supplement request list.
type ChecklistItem struct {
	Key            string   `json:"key"`
	Kind           string   `json:"kind"` // attachment | declaration
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Required       bool     `json:"required"`
	Satisfied      bool     `json:"satisfied"`
	Stale          bool     `json:"stale,omitempty"`
	State          string   `json:"state,omitempty"`
	Detail         string   `json:"detail"`
	CurrentVersion int      `json:"current_version,omitempty"`
	VersionCount   int      `json:"version_count,omitempty"`
	DependsOn      []string `json:"depends_on,omitempty"`
	MissingDeps    []string `json:"missing_deps,omitempty"`
	TestID         string   `json:"testid"`
}

// Checklist is the computed gap report for a case.
type Checklist struct {
	ArticleType            string          `json:"article_type"`
	TypeLabel              string          `json:"type_label"`
	HasType                bool            `json:"has_type"`
	Items                  []ChecklistItem `json:"items"`
	Missing                []ChecklistItem `json:"missing"`
	MissingAttachmentSlots []string        `json:"missing_attachment_slots"`
	OpenDeclarations       []string        `json:"open_declarations"`
	StaleDeclarations      []string        `json:"stale_declarations"`
	MissingCount           int             `json:"missing_count"`
	TotalCount             int             `json:"total_count"`
	ReadyCount             int             `json:"ready_count"`
	Submittable            bool            `json:"submittable"`
	GeneratedAt            string          `json:"generated_at"`
}

// ConsistencyReport proves the checklist and the final material set derive
// from the same schema and state.
type ConsistencyReport struct {
	OK                     bool     `json:"ok"`
	SchemaAttachmentIDs    []string `json:"schema_attachment_ids"`
	ChecklistAttachmentIDs []string `json:"checklist_attachment_ids"`
	MaterialSlotIDs        []string `json:"material_slot_ids"`
	ManifestSlotIDs        []string `json:"manifest_slot_ids,omitempty"`
	PendingSlotIDs         []string `json:"pending_slot_ids"`
	Problems               []string `json:"problems"`
}

func nextSeq(c *Case) int64 {
	c.Seq++
	return c.Seq
}

func addEvent(c *Case, kind, message, requestID string) Event {
	ev := Event{Seq: nextSeq(c), At: Stamp(), Kind: kind, Message: message, RequestID: requestID}
	c.Events = append(c.Events, ev)
	if len(c.Events) > 300 {
		c.Events = c.Events[len(c.Events)-300:]
	}
	c.UpdatedAt = ev.At
	return ev
}

func declarationState(c *Case, declID string) *DeclarationState {
	ds, ok := c.Declarations[declID]
	if !ok {
		ds = &DeclarationState{DeclID: declID, State: "open", History: []DeclHistoryEntry{}}
		c.Declarations[declID] = ds
	}
	if ds.History == nil {
		ds.History = []DeclHistoryEntry{}
	}
	return ds
}

// latestVersionSeq returns the seq of the newest uploaded version of a slot.
func latestVersionSeq(c *Case, slotID string) (int64, bool) {
	sa := c.Attachments[slotID]
	if sa == nil || len(sa.Versions) == 0 {
		return 0, false
	}
	return sa.Versions[len(sa.Versions)-1].Seq, true
}

// Evaluate computes the checklist from the current article type and case
// state. It is the single rule source used by both the API responses and the
// submit gate.
func Evaluate(c *Case, cat *Catalog) *Checklist {
	cl := &Checklist{
		GeneratedAt:            Stamp(),
		Items:                  []ChecklistItem{},
		Missing:                []ChecklistItem{},
		MissingAttachmentSlots: []string{},
		OpenDeclarations:       []string{},
		StaleDeclarations:      []string{},
	}
	t, ok := cat.Type(c.ArticleType)
	if !ok {
		cl.HasType = false
		cl.TypeLabel = "未选择文章类型"
		cl.Submittable = false
		return cl
	}
	cl.HasType = true
	cl.ArticleType = t.ID
	cl.TypeLabel = t.Label

	for _, sr := range t.Slots {
		sd, _ := cat.Slot(sr.SlotID)
		sa := c.Attachments[sr.SlotID]
		satisfied := sa != nil && len(sa.Versions) > 0
		item := ChecklistItem{
			Key: "attach:" + sr.SlotID, Kind: "attachment", ID: sr.SlotID,
			Label: sd.Label, Required: sr.Required, Satisfied: satisfied,
			TestID: "check-attachment-" + sr.SlotID,
		}
		if sa != nil && len(sa.Versions) > 0 {
			item.CurrentVersion = sa.CurrentVersion
			item.VersionCount = len(sa.Versions)
			item.Detail = fmt.Sprintf("已上传 %d 个版本，当前 v%d", len(sa.Versions), sa.CurrentVersion)
		} else if sr.Required {
			item.Detail = "缺少必需附件"
		} else {
			item.Detail = "可选附件，尚未上传"
		}
		if sr.Required && !satisfied {
			cl.MissingAttachmentSlots = append(cl.MissingAttachmentSlots, sr.SlotID)
			cl.Missing = append(cl.Missing, item)
		}
		cl.Items = append(cl.Items, item)
	}

	for _, dd := range t.Declarations {
		ds := c.Declarations[dd.ID]
		state := "open"
		var confirmedSeq int64
		reopenCount := 0
		if ds != nil {
			state = ds.State
			confirmedSeq = ds.ConfirmedSeq
			reopenCount = ds.ReopenCount
		}
		missingDeps := []string{}
		stale := false
		for _, dep := range dd.DependsOn {
			if seq, present := latestVersionSeq(c, dep); !present {
				missingDeps = append(missingDeps, dep)
			} else if state == "confirmed" && seq > confirmedSeq {
				stale = true
			}
		}
		satisfied := state == "confirmed" && !stale
		item := ChecklistItem{
			Key: "decl:" + dd.ID, Kind: "declaration", ID: dd.ID,
			Label: dd.Label, Required: true, Satisfied: satisfied,
			Stale: stale, State: state, DependsOn: append([]string{}, dd.DependsOn...),
			MissingDeps: missingDeps, TestID: "check-decl-" + dd.ID,
			Detail: declarationDetail(state, stale, missingDeps, reopenCount),
		}
		if !satisfied {
			cl.Missing = append(cl.Missing, item)
			if stale {
				cl.StaleDeclarations = append(cl.StaleDeclarations, dd.ID)
			} else {
				cl.OpenDeclarations = append(cl.OpenDeclarations, dd.ID)
			}
		}
		cl.Items = append(cl.Items, item)
	}

	cl.TotalCount = len(cl.Items)
	cl.ReadyCount = cl.TotalCount - len(cl.Missing)
	cl.MissingCount = len(cl.Missing)
	cl.Submittable = len(cl.MissingAttachmentSlots) == 0 &&
		len(cl.OpenDeclarations) == 0 && len(cl.StaleDeclarations) == 0
	return cl
}

func declarationDetail(state string, stale bool, missingDeps []string, reopenCount int) string {
	switch {
	case stale:
		return "依赖附件在确认后更新，需重新确认（提交补充材料后重开）"
	case state == "reopened":
		if reopenCount > 0 {
			return fmt.Sprintf("补充材料后已重开（第 %d 次），请重新确认", reopenCount)
		}
		return "已重开，请重新确认"
	case state == "confirmed" && len(missingDeps) > 0:
		return "已确认，但依赖附件尚缺"
	case state == "confirmed":
		return "已确认"
	default:
		return "待确认声明"
	}
}

// BuildManifest derives the exact final material collection from the same
// schema/state the checklist uses. Only currently applicable slots with
// versions are included; pending-zone items are excluded.
func BuildManifest(c *Case, cat *Catalog) MaterialManifest {
	manifest := MaterialManifest{Materials: []MaterialEntry{}, Declarations: []string{}, PendingExcluded: []string{}}
	t, ok := cat.Type(c.ArticleType)
	if !ok {
		return manifest
	}
	for _, sr := range t.Slots {
		sa := c.Attachments[sr.SlotID]
		if sa == nil || len(sa.Versions) == 0 {
			continue
		}
		sd, _ := cat.Slot(sr.SlotID)
		versions := append([]AttachmentVersion{}, sa.Versions...)
		manifest.Materials = append(manifest.Materials, MaterialEntry{
			SlotID: sa.SlotID, Label: sd.Label, Required: sr.Required,
			CurrentVersion: sa.CurrentVersion, VersionCount: len(sa.Versions),
			Versions: versions,
		})
	}
	for _, dd := range t.Declarations {
		ds := c.Declarations[dd.ID]
		if ds != nil && ds.State == "confirmed" {
			manifest.Declarations = append(manifest.Declarations, dd.ID)
		}
	}
	for _, p := range c.Pending {
		manifest.PendingExcluded = append(manifest.PendingExcluded, p.SlotID)
	}
	return manifest
}

// Consistency checks checklist/schema/material-set alignment before submit.
func Consistency(c *Case, cat *Catalog) ConsistencyReport {
	rep := ConsistencyReport{
		SchemaAttachmentIDs:    []string{},
		ChecklistAttachmentIDs: []string{},
		MaterialSlotIDs:        []string{},
		PendingSlotIDs:         []string{},
		Problems:               []string{},
	}
	t, ok := cat.Type(c.ArticleType)
	if !ok {
		rep.OK = true
		return rep
	}
	for _, sr := range t.Slots {
		rep.SchemaAttachmentIDs = append(rep.SchemaAttachmentIDs, sr.SlotID)
	}
	cl := Evaluate(c, cat)
	for _, item := range cl.Items {
		if item.Kind == "attachment" {
			rep.ChecklistAttachmentIDs = append(rep.ChecklistAttachmentIDs, item.ID)
		}
	}
	for _, m := range BuildManifest(c, cat).Materials {
		rep.MaterialSlotIDs = append(rep.MaterialSlotIDs, m.SlotID)
	}
	for _, p := range c.Pending {
		rep.PendingSlotIDs = append(rep.PendingSlotIDs, p.SlotID)
	}
	if strings.Join(rep.SchemaAttachmentIDs, ",") != strings.Join(rep.ChecklistAttachmentIDs, ",") {
		rep.Problems = append(rep.Problems, "清单附件行与当前文章类型 schema 不一致")
	}
	schemaSet := map[string]bool{}
	for _, id := range rep.SchemaAttachmentIDs {
		schemaSet[id] = true
	}
	for _, id := range rep.MaterialSlotIDs {
		if !schemaSet[id] {
			rep.Problems = append(rep.Problems, "最终材料集合包含非当前类型附件: "+id)
		}
	}
	pendingSet := map[string]bool{}
	for _, id := range rep.PendingSlotIDs {
		pendingSet[id] = true
	}
	for _, id := range rep.MaterialSlotIDs {
		if pendingSet[id] {
			rep.Problems = append(rep.Problems, "待处理区附件泄漏进最终材料集合: "+id)
		}
	}
	// Every active attachment map key must be a schema slot.
	for slotID := range c.Attachments {
		if !schemaSet[slotID] {
			rep.Problems = append(rep.Problems, "活动附件表存在隐藏槽位但未隔离: "+slotID)
		}
	}
	rep.OK = len(rep.Problems) == 0
	return rep
}

// SortedSlotIDs returns schema slot ids in catalog order (helper for tests).
func SortedSlotIDs(t ArticleTypeDef) []string {
	ids := make([]string, 0, len(t.Slots))
	for _, sr := range t.Slots {
		ids = append(ids, sr.SlotID)
	}
	sort.Strings(ids) // only used where ordering is irrelevant
	return ids
}
