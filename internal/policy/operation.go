package policy

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// OperationError 是模拟器操作的可预期错误（映射为 HTTP 状态）。
type OperationError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"-"`
}

func (e *OperationError) Error() string { return e.Code + ": " + e.Message }

// SimFault 是请求级故障注入：只影响携带它的当前请求，服务器不保存全局故障态。
type SimFault struct {
	Mode    string `json:"mode"` // ok | fail
	Status  int    `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
}

// PolicyItem 是批量操作中的单条嵌入声明。
type PolicyItem struct {
	EmbedID     string      `json:"embedId"`
	Declaration Declaration `json:"declaration"`
}

// OperationRequest 是“编辑内容嵌入策略操作”的统一请求体。
// 每个逻辑动作携带稳定的 ActionID；重试必须复用同一个 ActionID。
type OperationRequest struct {
	ActionID      string          `json:"actionId"`
	Action        string          `json:"action"` // validate|save-declaration|apply-batch|set-iframe-switch|import-document|reset
	DelayMs       int             `json:"delayMs"`
	Sim           *SimFault       `json:"sim,omitempty"`
	Document      *Document       `json:"document,omitempty"`
	EmbedID       string          `json:"embedId,omitempty"`
	Declaration   *Declaration    `json:"declaration,omitempty"`
	Items         []PolicyItem    `json:"items,omitempty"`
	IframeEnabled *bool           `json:"iframeEnabled,omitempty"`
	Import        json.RawMessage `json:"import,omitempty"`
	ClientAt      int64           `json:"clientAt,omitempty"`
}

// ItemResult 是单个嵌入在一次操作中的独立结果，成功/冲突互不合并。
type ItemResult struct {
	EmbedID    string      `json:"embedId"`
	EmbedCode  string      `json:"embedCode"`
	Kind       Kind        `json:"kind"`
	Status     string      `json:"status"` // ok | conflict
	Message    string      `json:"message"`
	Decision   Decision    `json:"decision"`
	Conflicts  []Conflict  `json:"conflicts"`
	Transition *Transition `json:"transition,omitempty"`
}

// IsolationReport 证明导入文档没有继承宿主旧权限。
type IsolationReport struct {
	HostDocumentID           string   `json:"hostDocumentId"`
	HostIframeEnabled        bool     `json:"hostIframeEnabled"`
	HostEmbedIDs             []string `json:"hostEmbedIds"`
	ImportedDocumentID       string   `json:"importedDocumentId"`
	ImportedIframeEnabled    bool     `json:"importedIframeEnabled"`
	ImportedEmbedIDs         []string `json:"importedEmbedIds"`
	InheritedHostPermissions bool     `json:"inheritedHostPermissions"`
	Notes                    []string `json:"notes"`
}

// EffectRecord 描述一次操作产生的模拟副作用；同一 ActionID 重放时保持不变。
type EffectRecord struct {
	EffectID  string   `json:"effectId"`
	Seq       int      `json:"seq"`
	ActionID  string   `json:"actionId"`
	Changes   []string `json:"changes"`
	CreatedAt int64    `json:"createdAt"`
}

// OperationResponse 是策略操作的统一响应。
type OperationResponse struct {
	OK          bool             `json:"ok"`
	ActionID    string           `json:"actionId"`
	Action      string           `json:"action"`
	Replayed    bool             `json:"replayed,omitempty"`
	Status      string           `json:"status"` // applied | conflict | imported | validated
	Message     string           `json:"message"`
	Document    *Document        `json:"document,omitempty"`
	Report      *Report          `json:"report,omitempty"`
	Results     []ItemResult     `json:"results"`
	Conflicts   []Conflict       `json:"conflicts"`
	Transitions []Transition     `json:"transitions"`
	Isolation   *IsolationReport `json:"isolation,omitempty"`
	Changes     []string         `json:"changes"`
	Effect      *EffectRecord    `json:"effect,omitempty"`
	ServerTS    int64            `json:"serverTs"`
	LatencyMs   int64            `json:"latencyMs,omitempty"`
}

// Process 按动作类型在请求作用域内计算结果；不触碰任何服务器共享文档状态。
func Process(req OperationRequest) (*OperationResponse, error) {
	if strings.TrimSpace(req.ActionID) == "" {
		return nil, &OperationError{Code: "ACTION_ID_REQUIRED", Message: "actionId 不能为空：重试必须携带稳定的动作编号", HTTPStatus: 400}
	}
	switch req.Action {
	case "validate":
		return processValidate(req)
	case "save-declaration":
		return processSave(req)
	case "apply-batch":
		return processBatch(req)
	case "set-iframe-switch":
		return processSwitch(req)
	case "import-document":
		return processImport(req)
	case "reset":
		return processReset(req)
	default:
		return nil, &OperationError{Code: "UNKNOWN_ACTION", Message: fmt.Sprintf("未知操作类型 %q", req.Action), HTTPStatus: 400}
	}
}

func requireDoc(req OperationRequest) (Document, error) {
	if req.Document == nil {
		return Document{}, &OperationError{Code: "DOCUMENT_REQUIRED", Message: "操作必须携带当前文档快照（请求作用域）", HTTPStatus: 400}
	}
	return *req.Document, nil
}

func processValidate(req OperationRequest) (*OperationResponse, error) {
	cur, err := requireDoc(req)
	if err != nil {
		return nil, err
	}
	rep := AnalyzeDocument(cur)
	resp := baseResp(req, "validated", "策略校验完成")
	resp.Document = &cur
	resp.Report = &rep
	resp.Conflicts = append([]Conflict{}, rep.Conflicts...)
	resp.Results = resultsFor(cur, cur, rep, nil, nil, "validate")
	if len(rep.Conflicts) > 0 {
		resp.Status = "conflict"
		resp.Message = fmt.Sprintf("校验发现 %d 条策略冲突，已定位到具体嵌入编号", len(rep.Conflicts))
	} else {
		resp.Message = "校验通过：全部嵌入的来源、权限与降级文本一致"
	}
	return resp, nil
}

func processSave(req OperationRequest) (*OperationResponse, error) {
	cur, err := requireDoc(req)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.EmbedID) == "" {
		return nil, &OperationError{Code: "EMBED_ID_REQUIRED", Message: "保存声明必须指定嵌入编号 embedId", HTTPStatus: 400}
	}
	if req.Declaration == nil {
		return nil, &OperationError{Code: "DECLARATION_REQUIRED", Message: "保存声明必须携带 declaration（来源/权限/降级文本）", HTTPStatus: 400}
	}
	next := cur.Clone()
	target, _ := next.FindEmbed(req.EmbedID)
	if target == nil {
		return nil, &OperationError{Code: "EMBED_NOT_FOUND", Message: fmt.Sprintf("嵌入编号 %s 不存在，无法保存声明", req.EmbedID), HTTPStatus: 404}
	}
	target.Declaration = normalizeDeclaration(*req.Declaration)
	changes := []string{fmt.Sprintf("独立保存 %s（%s）的允许来源、权限与降级文本", target.ID, KindLabel(target.Kind))}
	return buildMutationResp(req, cur, next, []string{target.ID}, nil, "policy-saved", "applied", changes,
		fmt.Sprintf("已保存 %s 的独立策略声明，仅影响该嵌入", target.ID))
}

func processBatch(req OperationRequest) (*OperationResponse, error) {
	cur, err := requireDoc(req)
	if err != nil {
		return nil, err
	}
	if len(req.Items) == 0 {
		return nil, &OperationError{Code: "ITEMS_REQUIRED", Message: "批量应用至少包含一条嵌入声明", HTTPStatus: 400}
	}
	next := cur.Clone()
	opConflicts := []Conflict{}
	changes := []string{}
	affected := []string{}
	order := []string{}
	counts := map[string]int{}
	for _, it := range req.Items {
		id := strings.TrimSpace(it.EmbedID)
		if id == "" {
			return nil, &OperationError{Code: "EMBED_ID_REQUIRED", Message: "批量条目中存在空嵌入编号", HTTPStatus: 400}
		}
		counts[id]++
		if !contains(order, id) {
			order = append(order, id)
		}
	}
	dupSet := map[string]bool{}
	for id, n := range counts {
		if n > 1 {
			dupSet[id] = true
		}
	}
	for _, id := range order {
		if dupSet[id] {
			e, _ := next.FindEmbed(id)
			if e != nil {
				opConflicts = append(opConflicts, conflictf(*e, "batch", CodeDuplicatePolicy,
					"同一批策略动作中对该嵌入出现 %d 条互相独立的声明，拒绝整组写入以避免状态混合", counts[id]))
			} else {
				opConflicts = append(opConflicts, Conflict{EmbedID: id, EmbedCode: id, Field: "batch",
					Code: CodeDuplicatePolicy, Message: fmt.Sprintf("[%s] 同一批动作中出现重复声明（%d 条）", id, counts[id])})
			}
			affected = append(affected, id)
			continue
		}
		// 找到该编号对应的唯一条目。
		var item PolicyItem
		for _, it := range req.Items {
			if it.EmbedID == id {
				item = it
				break
			}
		}
		target, _ := next.FindEmbed(id)
		if target == nil {
			opConflicts = append(opConflicts, Conflict{EmbedID: id, EmbedCode: id, Field: "batch",
				Code: CodeEmbedNotFound, Message: fmt.Sprintf("[%s] 批量动作指向的嵌入编号不存在", id)})
			affected = append(affected, id)
			continue
		}
		target.Declaration = normalizeDeclaration(item.Declaration)
		affected = append(affected, id)
		changes = append(changes, fmt.Sprintf("批量保存 %s（%s）声明", target.ID, KindLabel(target.Kind)))
	}
	resp, err := buildMutationResp(req, cur, next, affected, opConflicts, "batch-applied", "applied", changes,
		fmt.Sprintf("批量策略已处理 %d 个嵌入编号", len(order)))
	if err != nil {
		return nil, err
	}
	if len(opConflicts) > 0 {
		resp.Status = "conflict"
		resp.Message = fmt.Sprintf("批量动作存在 %d 处冲突，已定位到具体嵌入编号（见结果区）", len(opConflicts))
	}
	return resp, nil
}

func processSwitch(req OperationRequest) (*OperationResponse, error) {
	cur, err := requireDoc(req)
	if err != nil {
		return nil, err
	}
	if req.IframeEnabled == nil {
		return nil, &OperationError{Code: "SWITCH_VALUE_REQUIRED", Message: "iframe 开关操作必须携带 iframeEnabled 布尔值", HTTPStatus: 400}
	}
	next := cur.Clone()
	next.IframeEnabled = *req.IframeEnabled
	affected := []string{}
	for _, e := range next.Embeds {
		if e.Kind == KindIframe {
			affected = append(affected, e.ID)
		}
	}
	label := "开启"
	trigger := "iframe-enabled"
	if !next.IframeEnabled {
		label = "关闭"
		trigger = "iframe-disabled"
	}
	changes := []string{fmt.Sprintf("文档级 iframe 总开关%s；%d 个 iframe 嵌入按新策略静止并降级", label, len(affected))}
	resp, err := buildMutationResp(req, cur, next, affected, nil, trigger, "applied", changes,
		fmt.Sprintf("文档 iframe 开关已%s：已有 iframe 实例先静止再替换为静态占位", label))
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func processImport(req OperationRequest) (*OperationResponse, error) {
	var host Document
	if req.Document != nil {
		host = *req.Document
	}
	if len(req.Import) == 0 {
		return nil, &OperationError{Code: "IMPORT_PAYLOAD_REQUIRED", Message: "导入操作必须携带 import 文档 JSON", HTTPStatus: 400}
	}
	doc, isolation, conflicts, err := ImportDocument(req.Import, host)
	if err != nil {
		return nil, err
	}
	rep := AnalyzeDocument(doc)
	resp := baseResp(req, "imported", fmt.Sprintf("已导入《%s》：%d 个嵌入的声明均来自导入文档，未继承宿主权限", doc.Title, len(doc.Embeds)))
	d := doc
	resp.Document = &d
	resp.Report = &rep
	resp.Isolation = isolation
	resp.Conflicts = append([]Conflict{}, conflicts...)
	resp.Results = resultsFor(doc, doc, rep, nil, nil, "import")
	resp.Changes = []string{fmt.Sprintf("导入文档 %s（%d 个嵌入，独立来源/权限/降级文本）", doc.ID, len(doc.Embeds))}
	if len(conflicts) > 0 {
		resp.Status = "conflict"
		resp.Message = fmt.Sprintf("导入完成，但其中 %d 条策略冲突已定位到嵌入编号", len(conflicts))
	}
	return resp, nil
}

func processReset(req OperationRequest) (*OperationResponse, error) {
	doc := SeedDocument()
	rep := AnalyzeDocument(doc)
	resp := baseResp(req, "applied", "已重置为内置示例文档")
	d := doc
	resp.Document = &d
	resp.Report = &rep
	resp.Conflicts = append([]Conflict{}, rep.Conflicts...)
	resp.Results = resultsFor(doc, doc, rep, nil, nil, "reset")
	resp.Changes = []string{"重置示例文档与全部嵌入声明"}
	return resp, nil
}

// buildMutationResp 统一构造变更类操作的响应：逐嵌入结果 + 过渡计划。
func buildMutationResp(req OperationRequest, cur, next Document, affected []string,
	opConflicts []Conflict, trigger, status string, changes []string, message string) (*OperationResponse, error) {
	oldRep := AnalyzeDocument(cur)
	newRep := AnalyzeDocument(next)
	resp := baseResp(req, status, message)
	d := next
	resp.Document = &d
	resp.Report = &newRep
	resp.Changes = changes

	allConflicts := append([]Conflict{}, newRep.Conflicts...)
	allConflicts = append(allConflicts, opConflicts...)
	resp.Conflicts = allConflicts

	opByEmbed := map[string][]Conflict{}
	for _, c := range opConflicts {
		opByEmbed[c.EmbedID] = append(opByEmbed[c.EmbedID], c)
	}
	resp.Results = []ItemResult{}
	resp.Transitions = []Transition{}
	for _, id := range affected {
		e, _ := next.FindEmbed(id)
		if e == nil {
			cs := opByEmbed[id]
			resp.Results = append(resp.Results, ItemResult{
				EmbedID: id, EmbedCode: id, Status: "conflict",
				Message: firstConflictMessage(cs, "嵌入编号不存在"), Conflicts: cs,
			})
			continue
		}
		dec := newRep.Decisions[id]
		cs := append([]Conflict{}, newRep.ConflictBy[id]...)
		cs = append(cs, opByEmbed[id]...)
		item := ItemResult{
			EmbedID: id, EmbedCode: id, Kind: e.Kind,
			Decision:  dec,
			Conflicts: cs,
		}
		if len(cs) > 0 {
			item.Status = "conflict"
			item.Message = fmt.Sprintf("%s 存在 %d 条策略冲突", id, len(cs))
		} else if !dec.Active {
			item.Status = "ok"
			item.Message = fmt.Sprintf("%s 策略已生效：实例按权限静止并替换为静态占位（%s）", id, strings.Join(dec.Reasons, "；"))
		} else {
			item.Status = "ok"
			item.Message = fmt.Sprintf("%s 策略已生效：实例保持执行", id)
		}
		if oldD, hadOld := oldRep.Decisions[id]; hadOld {
			if tr := diffTransition(id, trigger, oldD, dec); tr != nil {
				item.Transition = tr
				resp.Transitions = append(resp.Transitions, *tr)
			}
		}
		resp.Results = append(resp.Results, item)
	}
	if len(opConflicts) > 0 {
		resp.Status = "conflict"
	}
	// 总体状态以“本次受影响条目的独立结果”为准：任一条目定位到冲突，
	// 整体即为 conflict；文档中与本次动作无关的既有冲突不改变本次状态。
	for _, item := range resp.Results {
		if item.Status == "conflict" {
			resp.Status = "conflict"
			break
		}
	}
	return resp, nil
}

func resultsFor(cur, next Document, rep Report, opConflicts []Conflict, _ []string, _ string) []ItemResult {
	out := []ItemResult{}
	for _, e := range next.Embeds {
		dec := rep.Decisions[e.ID]
		cs := append([]Conflict{}, rep.ConflictBy[e.ID]...)
		item := ItemResult{EmbedID: e.ID, EmbedCode: e.ID, Kind: e.Kind, Decision: dec, Conflicts: cs}
		if len(cs) > 0 {
			item.Status = "conflict"
			item.Message = fmt.Sprintf("%s 存在 %d 条策略冲突", e.ID, len(cs))
		} else if !dec.Active {
			item.Status = "ok"
			item.Message = fmt.Sprintf("%s 当前为静态占位：%s", e.ID, strings.Join(dec.Reasons, "；"))
		} else {
			item.Status = "ok"
			item.Message = fmt.Sprintf("%s 当前为执行中", e.ID)
		}
		out = append(out, item)
	}
	return out
}

func baseResp(req OperationRequest, status, message string) *OperationResponse {
	return &OperationResponse{
		OK:          true,
		ActionID:    req.ActionID,
		Action:      req.Action,
		Status:      status,
		Message:     message,
		Results:     []ItemResult{},
		Conflicts:   []Conflict{},
		Transitions: []Transition{},
		ServerTS:    time.Now().UnixMilli(),
	}
}

func normalizeDeclaration(in Declaration) Declaration {
	out := Declaration{
		Sources:      append([]string(nil), in.Sources...),
		Permissions:  map[string]bool{},
		FallbackText: in.FallbackText,
	}
	for k, v := range in.Permissions {
		out.Permissions[k] = v
	}
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func firstConflictMessage(cs []Conflict, fallback string) string {
	if len(cs) > 0 {
		return cs[0].Message
	}
	return fallback
}
