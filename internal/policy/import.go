package policy

import (
	"encoding/json"
	"fmt"
	"time"
)

// ImportDocument 只从导入载荷构造全新文档：每条嵌入的来源、权限、
// 降级文本都来自载荷本身；宿主文档 host 仅用于生成隔离报告，
// 其开关与声明绝不会被合并进导入结果。
func ImportDocument(raw json.RawMessage, host Document) (Document, *IsolationReport, []Conflict, error) {
	var doc Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Document{}, nil, nil, &OperationError{
			Code: CodeInvalidImport, Message: "导入文档不是合法 JSON：" + err.Error(), HTTPStatus: 400,
		}
	}
	if len(doc.Embeds) == 0 {
		return Document{}, nil, nil, &OperationError{
			Code: CodeInvalidImport, Message: "导入文档缺少 embeds 嵌入列表", HTTPStatus: 400,
		}
	}
	if doc.Title == "" {
		doc.Title = "导入文档"
	}
	if doc.ID == "" {
		doc.ID = fmt.Sprintf("doc-import-%d", time.Now().UnixMilli())
	}
	doc.Imported = true
	if doc.SourceLabel == "" {
		doc.SourceLabel = "导入文档"
	}
	doc.UpdatedAt = time.Now().UnixMilli()

	importedIDs := make([]string, 0, len(doc.Embeds))
	for i := range doc.Embeds {
		e := &doc.Embeds[i]
		if e.ID == "" {
			e.ID = fmt.Sprintf("EMB-IMP-%03d", i+1)
		}
		if e.Kind == "" {
			return Document{}, nil, nil, &OperationError{
				Code:       CodeInvalidImport,
				Message:    fmt.Sprintf("导入嵌入 %s 缺少 kind（video|code|chart|iframe）", e.ID),
				HTTPStatus: 400,
			}
		}
		if _, ok := permCatalog[e.Kind]; !ok {
			return Document{}, nil, nil, &OperationError{
				Code:       CodeInvalidImport,
				Message:    fmt.Sprintf("导入嵌入 %s 的类型 %q 不受支持", e.ID, e.Kind),
				HTTPStatus: 400,
			}
		}
		if e.Declaration.Permissions == nil {
			// 导入缺失权限声明时采用安全默认（全部 false），而不是沿用宿主权限。
			e.Declaration.Permissions = map[string]bool{}
		}
		if e.Declaration.Sources == nil {
			e.Declaration.Sources = []string{}
		}
		importedIDs = append(importedIDs, e.ID)
	}

	hostIDs := make([]string, 0, len(host.Embeds))
	for _, e := range host.Embeds {
		hostIDs = append(hostIDs, e.ID)
	}
	report := AnalyzeDocument(doc)
	isolation := &IsolationReport{
		HostDocumentID:           host.ID,
		HostIframeEnabled:        host.IframeEnabled,
		HostEmbedIDs:             hostIDs,
		ImportedDocumentID:       doc.ID,
		ImportedIframeEnabled:    doc.IframeEnabled,
		ImportedEmbedIDs:         importedIDs,
		InheritedHostPermissions: false,
		Notes: []string{
			"导入文档的每条嵌入声明（允许来源 / 权限 / 降级文本）均只来自导入载荷",
			fmt.Sprintf("宿主文档 iframe 开关=%v 不会作用于导入文档（导入文档自身开关=%v）", host.IframeEnabled, doc.IframeEnabled),
			"导入过程未读取或合并宿主的任何权限映射",
		},
	}
	return doc, isolation, report.Conflicts, nil
}
