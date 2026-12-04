package perm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type permissionBody struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func (a *API) handleSetPermission(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cap, ok := capabilityFromPath(w, r)
	if !ok {
		return
	}
	var body permissionBody
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	decision := Decision(body.Decision)
	if decision != DecisionAllow && decision != DecisionDeny {
		writeAPIError(w, http.StatusBadRequest, "invalid_decision", fmt.Errorf("decision 必须是 allow 或 deny"))
		return
	}
	cell, err := a.Store.SetOverride(id, cap, decision, OriginUser, "", body.Reason)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cell": cell, "revision": a.Store.Revision()})
}

func (a *API) handleRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cap, ok := capabilityFromPath(w, r)
	if !ok {
		return
	}
	cell, err := a.Store.Revoke(id, cap)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cell":     cell,
		"revoked":  true,
		"message":  "权限已撤回，插件对应入口立即失效",
		"revision": a.Store.Revision(),
	})
}

func (a *API) handleClearPermission(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cap, ok := capabilityFromPath(w, r)
	if !ok {
		return
	}
	cell, err := a.Store.ClearOverride(id, cap)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cell": cell, "revision": a.Store.Revision()})
}

func (a *API) handleInvoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cap, ok := capabilityFromPath(w, r)
	if !ok {
		return
	}
	var req InvokeRequest
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "bad_request", err)
			return
		}
	}
	resp := a.Gateway.Invoke(r.Context(), id, cap, req)

	if resp.Error != nil {
		status := http.StatusBadGateway
		switch resp.Error.Code {
		case "plugin_not_found":
			status = http.StatusNotFound
		case "undeclared_capability", "permission_denied":
			status = http.StatusForbidden
		case "capability_timeout":
			status = http.StatusGatewayTimeout
		case "call_canceled", "capability_error", "evaluation_failed":
			status = http.StatusBadGateway
		}
		// Terminal failures become relocatable unhandled items.
		a.Store.AddIncident(
			id, resp.BuildID, cap, resp.Error.Source, resp.Error.SourceRef,
			fmt.Sprintf("%s/%s 调用失败：%s", id, cap, resp.Error.Code),
			resp.Error.Reason,
		)
		writeJSON(w, status, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) handleDownload(w http.ResponseWriter, r *http.Request) {
	rec, ok := a.Store.GetDownload(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, "download_not_found", fmt.Errorf("下载凭证不存在或已过期"))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, rec.Filename))
	w.Header().Set("X-Plugin-Id", rec.PluginID)
	_, _ = w.Write([]byte(rec.Content))
}

func (a *API) handleMessages(w http.ResponseWriter, r *http.Request) {
	limit := 50
	writeJSON(w, http.StatusOK, map[string]any{"messages": a.Store.Messages(limit)})
}

func (a *API) handleListReviews(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "all" {
		status = ""
	}
	if status != "" && status != string(ReviewOpen) && status != string(ReviewResolved) && status != string(ReviewDismissed) {
		writeAPIError(w, http.StatusBadRequest, "invalid_status", fmt.Errorf("status 必须是 open|resolved|dismissed"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    a.Store.ListReviews(status),
		"open":     a.Store.ListReviews(string(ReviewOpen)),
		"revision": a.Store.Revision(),
	})
}

func (a *API) handleGetReview(w http.ResponseWriter, r *http.Request) {
	item, err := a.Store.GetReview(r.PathValue("id"))
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

type resolveReviewBody struct {
	Decision string `json:"decision"`
}

func (a *API) handleResolveReview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body resolveReviewBody
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	var decision *Decision
	if body.Decision != "" {
		d := Decision(body.Decision)
		if d != DecisionAllow && d != DecisionDeny {
			writeAPIError(w, http.StatusBadRequest, "invalid_decision", fmt.Errorf("decision 必须是 allow 或 deny"))
			return
		}
		decision = &d
	}
	item, cell, changed, err := a.Store.ResolveReview(id, decision)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	resp := map[string]any{"item": item, "changed": changed, "revision": a.Store.Revision()}
	if cell != nil {
		resp["cell"] = *cell
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) handleDismissReview(w http.ResponseWriter, r *http.Request) {
	item, changed, err := a.Store.DismissReview(r.PathValue("id"))
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item, "changed": changed, "revision": a.Store.Revision()})
}

func (a *API) handleLocate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if itemID := q.Get("itemId"); itemID != "" {
		route, item, err := a.Store.LocateReview(itemID)
		if err != nil {
			mapDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"route": route, "locator": item.Locator, "item": item,
			"hash": item.Locator,
		})
		return
	}
	pid := q.Get("pluginId")
	cap := Capability(q.Get("capability"))
	if pid == "" || cap == "" {
		writeAPIError(w, http.StatusBadRequest, "bad_request", fmt.Errorf("需要 itemId 或 pluginId+capability"))
		return
	}
	route, cell, err := a.Store.LocateCell(pid, cap)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"route": route, "locator": cell.Locator, "hash": cell.Locator, "cell": cell,
	})
}

func (a *API) handleExport(w http.ResponseWriter, r *http.Request) {
	data, err := a.Store.ExportJSON()
	if err != nil {
		mapDomainError(w, err)
		return
	}
	filename := fmt.Sprintf("plugin-permissions-%s.json", time.Now().UTC().Format("20060102T150405Z"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (a *API) handleImport(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(http.MaxBytesReader(w, r.Body, 8<<20)); err != nil {
		writeAPIError(w, http.StatusBadRequest, "read_failed", err)
		return
	}
	report, err := a.Store.Import(buf.Bytes())
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report, "revision": a.Store.Revision()})
}
