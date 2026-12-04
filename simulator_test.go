package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"embedpolicy/internal/policy"
)

func newTestSimulator(t *testing.T) *Simulator {
	t.Helper()
	s := NewSimulator()
	s.sleep = func(time.Duration) {} // 测试不等待模拟延迟
	return s
}

func postOp(s *Simulator, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/policy/operations", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleOperation(rec, req)
	return rec
}

func TestHealthAndBootstrap(t *testing.T) {
	s := newTestSimulator(t)
	rec := httptest.NewRecorder()
	s.handleHealth(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "request-scoped") {
		t.Fatalf("health 异常: %d %s", rec.Code, rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	s.handleBootstrap(rec2, httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("bootstrap 状态 %d", rec2.Code)
	}
	var boot struct {
		Document policy.Document `json:"document"`
		Report   policy.Report   `json:"report"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &boot); err != nil {
		t.Fatal(err)
	}
	if len(boot.Document.Embeds) != 5 {
		t.Fatalf("种子应有 5 个嵌入，got %d", len(boot.Document.Embeds))
	}
	found := false
	for _, c := range boot.Report.Conflicts {
		if c.EmbedID == "EMB-005" {
			found = true
		}
	}
	if !found {
		t.Fatal("bootstrap 分析结果应包含 EMB-005 冲突")
	}
}

func TestOperationSuccessReturnsPerEmbedResults(t *testing.T) {
	s := newTestSimulator(t)
	doc := policy.SeedDocument()
	orig := doc.Embeds[3].Declaration
	decl := policy.Declaration{
		Sources:      append([]string(nil), orig.Sources...),
		Permissions:  map[string]bool{},
		FallbackText: orig.FallbackText,
	}
	for k, v := range orig.Permissions {
		decl.Permissions[k] = v
	}
	decl.Permissions[policy.PermExecute] = false
	body := mustJSON(t, map[string]any{
		"actionId": "act-http-1", "action": "save-declaration", "delayMs": 5,
		"document": doc, "embedId": "EMB-004", "declaration": decl,
	})
	rec := postOp(s, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp policy.OperationResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != "applied" || resp.Effect == nil || resp.Effect.EffectID == "" {
		t.Fatalf("响应状态/副作用异常: %+v", resp)
	}
	if len(resp.Transitions) != 1 || resp.Transitions[0].EmbedID != "EMB-004" {
		t.Fatalf("应返回 EMB-004 两阶段过渡: %+v", resp.Transitions)
	}
}

func TestIdempotentRetryReplaysSameEffect(t *testing.T) {
	s := newTestSimulator(t)
	doc := policy.SeedDocument()
	body := mustJSON(t, map[string]any{
		"actionId": "act-retry-1", "action": "validate", "delayMs": 1,
		"document": doc,
	})
	first := postOp(s, body)
	if first.Code != http.StatusOK {
		t.Fatalf("首次请求失败: %d %s", first.Code, first.Body.String())
	}
	var r1 policy.OperationResponse
	_ = json.Unmarshal(first.Body.Bytes(), &r1)

	// 重试：相同 actionId、相同载荷。
	second := postOp(s, body)
	if second.Code != http.StatusOK {
		t.Fatalf("重试请求失败: %d", second.Code)
	}
	var r2 policy.OperationResponse
	_ = json.Unmarshal(second.Body.Bytes(), &r2)
	if !r2.Replayed {
		t.Fatal("相同 actionId 的重试应命中幂等缓存并标记 replayed")
	}
	if r2.Effect == nil || r1.Effect == nil || r2.Effect.EffectID != r1.Effect.EffectID || r2.Effect.Seq != r1.Effect.Seq {
		t.Fatalf("重试不得产生新副作用: first=%+v second=%+v", r1.Effect, r2.Effect)
	}

	// 不同 actionId 是新动作，副作用序号递增。
	body2 := strings.Replace(body, "act-retry-1", "act-retry-2", 1)
	third := postOp(s, body2)
	var r3 policy.OperationResponse
	_ = json.Unmarshal(third.Body.Bytes(), &r3)
	if r3.Effect == nil || r3.Effect.Seq <= r1.Effect.Seq {
		t.Fatalf("新动作应分配新序号: %+v", r3.Effect)
	}
}

func TestRequestScopedFaultDoesNotLeak(t *testing.T) {
	s := newTestSimulator(t)
	doc := policy.SeedDocument()
	failBody := mustJSON(t, map[string]any{
		"actionId": "act-fail-1", "action": "validate", "delayMs": 1,
		"sim":      map[string]string{"mode": "fail", "message": "注入失败"},
		"document": doc,
	})
	rec := postOp(s, failBody)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("故障请求应 500，got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "SIMULATED_FAILURE") {
		t.Fatalf("应返回模拟失败错误码: %s", rec.Body.String())
	}

	// 故障只作用于当前请求：下一个正常请求立即成功，服务器无全局故障态。
	okBody := mustJSON(t, map[string]any{
		"actionId": "act-after-fail", "action": "validate", "delayMs": 1,
		"document": doc,
	})
	rec2 := postOp(s, okBody)
	if rec2.Code != http.StatusOK {
		t.Fatalf("故障不应泄漏到后续请求，got %d body=%s", rec2.Code, rec2.Body.String())
	}
}

func TestMissingActionIDRejected(t *testing.T) {
	s := newTestSimulator(t)
	rec := postOp(s, `{"action":"validate","document":{}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺少 actionId 应 400，got %d", rec.Code)
	}
}

func TestBadJSONRejected(t *testing.T) {
	s := newTestSimulator(t)
	rec := postOp(s, `{not-json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应 400，got %d", rec.Code)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
