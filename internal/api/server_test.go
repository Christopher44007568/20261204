package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"procurement-compliance/internal/contract"
)

func newTestServer() http.Handler {
	return NewServer(contract.NewStore(), "").Handler()
}

func postJSON(t *testing.T, handler http.Handler, path string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("序列化请求失败: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	return rec.Code, resp
}

func getJSON(t *testing.T, handler http.Handler, path string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	return rec.Code, resp
}

func TestEvaluateAndSubmitEndpoints(t *testing.T) {
	handler := newTestServer()

	status, eval := postJSON(t, handler, "/api/rules/evaluate", map[string]any{
		"category": "service",
		"amount":   6000000,
		"answers":  map[string]any{},
	})
	if status != http.StatusOK {
		t.Fatalf("评估接口状态码 = %d", status)
	}
	if eval["riskLevel"].(float64) != 3 {
		t.Fatalf("高金额服务风险等级 = %v, want 3", eval["riskLevel"])
	}

	status, submit := postJSON(t, handler, "/api/rules/submit", map[string]any{
		"category": "service",
		"amount":   6000000,
		"answers":  map[string]any{"D01": map[string]string{"value": "yes"}},
	})
	if status != http.StatusOK || submit["allowed"].(bool) {
		t.Fatalf("未完成必填项时提交应被拦截: %+v", submit)
	}
	missing, _ := submit["missing"].([]any)
	if len(missing) == 0 {
		t.Fatalf("拦截响应应包含缺失控制项: %+v", submit)
	}
}

func TestContractEndToEnd(t *testing.T) {
	handler := newTestServer()

	status, keys := getJSON(t, handler, "/api/contracts/business-keys")
	if status != http.StatusOK {
		t.Fatalf("业务键列表状态码 = %d", status)
	}
	list, _ := keys["businessKeys"].([]any)
	if len(list) != 1 || list[0] != "PO-2026-0001" {
		t.Fatalf("业务键列表异常: %+v", list)
	}

	status, record := getJSON(t, handler, "/api/contracts/PO-2026-0001")
	if status != http.StatusOK {
		t.Fatalf("按业务键查询合同失败: %d", status)
	}
	if record["statusLabel"] != "待审草稿" {
		t.Fatalf("合同记录缺少明确状态: %+v", record["statusLabel"])
	}

	status, filtered := postJSON(t, handler, "/api/contracts/PO-2026-0001/filter", map[string]any{
		"statuses": []string{"synced"},
	})
	if status != http.StatusOK {
		t.Fatalf("过滤接口状态码 = %d", status)
	}
	if filtered["hiddenCount"].(float64) != 3 {
		t.Fatalf("过滤隐藏行数 = %v, want 3", filtered["hiddenCount"])
	}

	status, rollback := postJSON(t, handler, "/api/contracts/PO-2026-0001/rollback/CP-2026-10-01", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("回退接口状态码 = %d", status)
	}
	stats, _ := rollback["stats"].(map[string]any)
	if stats["synced"].(float64) != 1 || stats["pendingReview"].(float64) != 0 {
		t.Fatalf("回退后待审草稿不能计入已同步: %+v", stats)
	}

	status, errResp := getJSON(t, handler, "/api/contracts/MISSING")
	if status != http.StatusNotFound || errResp["error"] == "" {
		t.Fatalf("缺失业务键应返回 404 与错误信息: %d %+v", status, errResp)
	}
}

func TestUnknownStatusRejected(t *testing.T) {
	handler := newTestServer()
	status, _ := postJSON(t, handler, "/api/contracts/PO-2026-0001/lines/L1/status", map[string]any{
		"status": "bogus",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("非法合同状态应返回 400, got %d", status)
	}
}
