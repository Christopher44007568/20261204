package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"publication-correction/internal/correction"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	svc := correction.NewService(correction.NewStore())
	handler := NewHandler(svc)
	mux := http.NewServeMux()
	handler.Register(mux)
	return mux
}

func doJSON(t *testing.T, h http.Handler, method, path, entry, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if entry != "" {
		req.Header.Set("X-Entry-Point", entry)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	return rec.Code, payload
}

const validBody = `{"editionId":"ed-1","paragraphId":"p-2","channelIds":["ch-web"],"errorType":"factual","correctText":"接口层更正文本","plan":"接口层传播计划"}`

func TestHTTPCreateConflictAndMerge(t *testing.T) {
	h := newTestServer(t)

	code, body := doJSON(t, h, http.MethodPost, "/api/corrections", "entry-a", validBody)
	if code != http.StatusOK || body["ok"] != true {
		t.Fatalf("首次创建应成功，code=%d body=%v", code, body)
	}
	firstID := body["data"].(map[string]any)["id"].(string)

	secondBody := `{"editionId":"ed-1","paragraphId":"p-2","channelIds":["ch-pdf"],"errorType":"typo","correctText":"第二条更正","plan":"第二个计划"}`
	code, body = doJSON(t, h, http.MethodPost, "/api/corrections", "entry-b", secondBody)
	if code != http.StatusOK {
		t.Fatalf("第二次创建应成功: %v", body)
	}
	secondID := body["data"].(map[string]any)["id"].(string)

	code, body = doJSON(t, h, http.MethodPost, "/api/releases/generate", "entry-a", `{}`)
	if code != http.StatusConflict {
		t.Fatalf("冲突未解决应返回 409，实际 %d", code)
	}

	code, conflictsBody := doJSON(t, h, http.MethodGet, "/api/conflicts", "", `{}`)
	if code != http.StatusOK {
		t.Fatalf("冲突查询失败: %v", conflictsBody)
	}
	conflicts := conflictsBody["data"].([]any)
	if len(conflicts) != 1 {
		t.Fatalf("应恰好有一个冲突，实际 %d", len(conflicts))
	}
	conflictID := conflicts[0].(map[string]any)["id"].(string)

	mergeBody := `{"conflictId":"` + conflictID + `","keepId":"` + firstID +
		`","channelIds":["ch-web","ch-pdf"],"errorType":"factual","correctText":"合并文本","plan":"合并计划"}`
	code, body = doJSON(t, h, http.MethodPost, "/api/conflicts/merge", "entry-a", mergeBody)
	if code != http.StatusOK {
		t.Fatalf("合并应成功，code=%d body=%v", code, body)
	}

	code, body = doJSON(t, h, http.MethodPost, "/api/releases/generate", "entry-a", `{}`)
	if code != http.StatusOK {
		t.Fatalf("合并后发布应成功，实际 %d: %v", code, body)
	}
	pkgs := body["data"].([]any)
	if len(pkgs) != 2 {
		t.Fatalf("应按两个渠道生成独立发布包，实际 %d", len(pkgs))
	}

	code, body = doJSON(t, h, http.MethodPost,
		"/api/corrections/"+secondID+"/withdraw", "entry-b", `{"reason":"不应允许撤回已合并记录"}`)
	if code != http.StatusConflict {
		t.Fatalf("已合并记录撤回应返回 409，实际 %d: %v", code, body)
	}
}

func TestHTTPBoundaryDataAndValidation(t *testing.T) {
	h := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/boundary-data", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("边界数据端点失败: %d", rec.Code)
	}

	code, body := doJSON(t, h, http.MethodPost, "/api/corrections", "entry-a",
		`{"editionId":"ed-2","paragraphId":"p-1","channelIds":["ch-web"],"errorType":"factual","correctText":"跨版本","plan":"计划"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("段落版本不匹配应返回 400，实际 %d", code)
	}
	if body["ok"] != false {
		t.Fatalf("错误响应应包含 ok=false: %v", body)
	}

	code, _ = doJSON(t, h, http.MethodPost, "/api/corrections", "entry-a",
		`{"editionId":"ed-1","paragraphId":"p-1","channelIds":["ch-web"],"errorType":"factual","correctText":"文本","plan":"计划","unknown":1}`)
	if code != http.StatusBadRequest {
		t.Fatalf("未知字段应被拒绝，实际 %d", code)
	}
}

func TestHTTPCheckpointRollbackRestoresDraftOwner(t *testing.T) {
	h := newTestServer(t)

	draftBody := `{"ownerType":"new-correction","ownerId":"form-new","editionId":"ed-1","paragraphId":"p-1","channelIds":["ch-web"],"errorType":"omission","correctText":"暂存","plan":"计划"}`
	if code, body := doJSON(t, h, http.MethodPut, "/api/drafts", "entry-a", draftBody); code != http.StatusOK {
		t.Fatalf("暂存失败: %d %v", code, body)
	}
	code, body := doJSON(t, h, http.MethodPost, "/api/checkpoints", "entry-a", `{"label":"接口检查点"}`)
	if code != http.StatusOK {
		t.Fatalf("创建检查点失败: %v", body)
	}
	cpID := body["data"].(map[string]any)["id"].(string)

	doJSON(t, h, http.MethodPost, "/api/corrections", "entry-a", validBody)
	code, body = doJSON(t, h, http.MethodPost, "/api/checkpoints/"+cpID+"/rollback", "entry-a", `{}`)
	if code != http.StatusOK {
		t.Fatalf("回滚失败: %v", body)
	}

	code, body = doJSON(t, h, http.MethodGet, "/api/drafts", "", `{}`)
	if code != http.StatusOK {
		t.Fatalf("暂存查询失败: %v", body)
	}
	drafts := body["data"].([]any)
	if len(drafts) != 1 {
		t.Fatalf("回滚应恢复一份暂存，实际 %d", len(drafts))
	}
	draft := drafts[0].(map[string]any)
	if draft["ownerType"] != "new-correction" || draft["ownerId"] != "form-new" {
		t.Fatalf("暂存必须携带所属对象: %v", draft)
	}
}
