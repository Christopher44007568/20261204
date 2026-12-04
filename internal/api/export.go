package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"local-annotator/internal/store"
)

type safeLocator struct {
	StartXPath  string   `json:"startXPath"`
	StartOffset int      `json:"startOffset"`
	EndXPath    string   `json:"endXPath"`
	EndOffset   int      `json:"endOffset"`
	Prefix      safeText `json:"prefix"`
	Suffix      safeText `json:"suffix"`
}

type safeExcerpt struct {
	ID          string      `json:"id"`
	Text        safeText    `json:"text"`
	TitlePath   safeText    `json:"titlePath"`
	SourceID    safeText    `json:"sourceId"`
	SourcePath  safeText    `json:"sourcePath"`
	SourceTitle safeText    `json:"sourceTitle"`
	Note        safeText    `json:"note"`
	Status      string      `json:"status"`
	Locator     safeLocator `json:"locator"`
	CreatedAt   string      `json:"createdAt"`
	UpdatedAt   string      `json:"updatedAt"`
}

type safeExport struct {
	Schema   string        `json:"schema"`
	Kind     string        `json:"kind"`
	Exported string        `json:"exportedAt"`
	Count    int           `json:"count"`
	Excerpts []safeExcerpt `json:"excerpts"`
}

func toSafe(items []store.Excerpt) safeExport {
	out := safeExport{
		Schema:   "local-annotator.export/v1",
		Kind:     "safe-notes",
		Exported: time.Now().UTC().Format(time.RFC3339),
		Count:    len(items),
		Excerpts: make([]safeExcerpt, 0, len(items)),
	}
	for _, item := range items {
		out.Excerpts = append(out.Excerpts, safeExcerpt{
			ID:          item.ID,
			Text:        safeText(item.Text),
			TitlePath:   safeText(item.TitlePath),
			SourceID:    safeText(item.SourceID),
			SourcePath:  safeText(item.SourcePath),
			SourceTitle: safeText(item.SourceTitle),
			Note:        safeText(item.Note),
			Status:      item.Status,
			Locator: safeLocator{
				StartXPath:  item.Locator.StartXPath,
				StartOffset: item.Locator.StartOffset,
				EndXPath:    item.Locator.EndXPath,
				EndOffset:   item.Locator.EndOffset,
				Prefix:      safeText(item.Locator.Prefix),
				Suffix:      safeText(item.Locator.Suffix),
			},
			CreatedAt: item.CreatedAt.Format(time.RFC3339),
			UpdatedAt: item.UpdatedAt.Format(time.RFC3339),
		})
	}
	return out
}

func toPlainText(items []store.Excerpt) string {
	var b strings.Builder
	fmt.Fprintf(&b, "网页摘录导出（纯文本）\n导出时间：%s\n摘录数量：%d\n",
		time.Now().UTC().Format(time.RFC3339), len(items))
	b.WriteString("说明：本文件仅包含纯文本，来源页面脚本与 HTML 标签均已移除。\n")
	for i, item := range items {
		b.WriteString("\n===== 摘录 " + fmt.Sprint(i+1) + " =====\n")
		fmt.Fprintf(&b, "状态：%s\n", safePlain(item.Status))
		fmt.Fprintf(&b, "标题：%s\n", safePlain(item.SourceTitle))
		fmt.Fprintf(&b, "标题路径：%s\n", safePlain(item.TitlePath))
		fmt.Fprintf(&b, "来源身份：%s\n", safePlain(item.SourceID))
		fmt.Fprintf(&b, "来源路径：%s\n", safePlain(item.SourcePath))
		fmt.Fprintf(&b, "引文：%s\n", safePlain(item.Text))
		if item.Note != "" {
			fmt.Fprintf(&b, "笔记：%s\n", safePlain(item.Note))
		}
		fmt.Fprintf(&b, "创建时间：%s\n", item.CreatedAt.Format(time.RFC3339))
	}
	return b.String()
}

// Export 只输出纯文本（text/plain）或安全笔记 JSON（application/json），
// 两种格式都经过脚本/标签剥离，绝不携带来源页面中的可执行 HTML。
func (s *Server) Export(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	sourceID := r.URL.Query().Get("sourceId")
	var items []store.Excerpt
	if sourceID != "" {
		items = s.Store.ListBySource(sourceID)
	} else {
		items = s.Store.List()
	}
	if r.URL.Query().Get("format") == "txt" {
		body := toPlainText(items)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="excerpts.txt"`)
		_, _ = w.Write([]byte(body))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="excerpts.safe.json"`)
	writeJSON(w, http.StatusOK, toSafe(items))
}
