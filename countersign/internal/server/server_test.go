package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"countersign/internal/domain"
	"countersign/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	st := store.New(path, time.Now)
	st.SetReviewers([]string{"r1", "r2"})
	st.CreateItem("i1", "测试项", "内容")
	ts := httptest.NewServer(New(st).Handler())
	t.Cleanup(ts.Close)
	return ts, st
}

func doJSON(t *testing.T, method, url, key string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	return resp, out
}

func TestIdempotentRetryKeepsSingleResult(t *testing.T) {
	ts, _ := newTestServer(t)
	payload := map[string]string{"decision": "approve", "comment": "第一次投递"}

	r1, _ := doJSON(t, http.MethodPut, ts.URL+"/api/items/i1/opinions/r1", "key-100", payload)
	if r1.StatusCode != http.StatusOK || r1.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("first write: status=%d replay=%q", r1.StatusCode, r1.Header.Get("Idempotent-Replayed"))
	}

	// 模拟回到前台后的重复投递，载荷即使被改动也只返回首次结果。
	dup := map[string]string{"decision": "reject", "comment": "重复投递不应生效"}
	r2, body2 := doJSON(t, http.MethodPut, ts.URL+"/api/items/i1/opinions/r1", "key-100", dup)
	if r2.StatusCode != http.StatusOK || r2.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: status=%d replay=%q", r2.StatusCode, r2.Header.Get("Idempotent-Replayed"))
	}

	item := body2["item"].(map[string]any)
	opinions := item["opinions"].(map[string]any)
	r1op := opinions["r1"].(map[string]any)
	if len(r1op["versions"].([]any)) != 1 {
		t.Fatalf("重复投递产生了多余版本: %v", r1op["versions"])
	}
}

func TestOfflineModeReturns503AndModeEndpointStaysAvailable(t *testing.T) {
	ts, _ := newTestServer(t)

	r, _ := doJSON(t, http.MethodPut, ts.URL+"/api/mode", "", map[string]string{"mode": "offline"})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("switch mode: %d", r.StatusCode)
	}

	resp, err := http.Get(ts.URL + "/api/summary")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("offline want 503, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 模式接口自身必须可用，才能切回成功后本地重试。
	resp2, err := http.Get(ts.URL + "/api/mode")
	if err != nil {
		t.Fatal(err)
	}
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("mode endpoint unavailable offline: %d", resp2.StatusCode)
	}
	resp2.Body.Close()
}

func TestTimeoutModeHoldsRequest(t *testing.T) {
	ts, _ := newTestServer(t)
	doJSON(t, http.MethodPut, ts.URL+"/api/mode", "", map[string]string{"mode": "timeout"})

	client := &http.Client{Timeout: 300 * time.Millisecond}
	start := time.Now()
	_, err := client.Get(ts.URL + "/api/summary")
	if err == nil {
		t.Fatal("期望客户端先超时")
	}
	if time.Since(start) > timeoutHold {
		t.Fatal("客户端超时应早于服务端挂起结束")
	}

	// 切回成功后请求立即恢复，支持本地重试。
	doJSON(t, http.MethodPut, ts.URL+"/api/mode", "", map[string]string{"mode": "success"})
	resp, err := http.Get(ts.URL + "/api/summary")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("retry after recovery: err=%v status=%v", err, resp)
	}
	resp.Body.Close()
}

func TestClosedItemRejectsWritesButKeepsOpinions(t *testing.T) {
	ts, st := newTestServer(t)
	if _, err := st.UpsertOpinion("i1", "r1", domain.DecisionApprove, "ok"); err != nil {
		t.Fatal(err)
	}
	doJSON(t, http.MethodPut, ts.URL+"/api/items/i1/closed", "close-1",
		map[string]any{"closed": true, "actor": "admin"})

	r, body := doJSON(t, http.MethodPut, ts.URL+"/api/items/i1/opinions/r2", "op-1",
		map[string]string{"decision": "approve"})
	if r.StatusCode != http.StatusConflict || body["error"] != "item_closed" {
		t.Fatalf("closed write want 409 item_closed, got %d %v", r.StatusCode, body)
	}

	it, _ := st.GetItem("i1")
	if !it.Closed || len(it.Opinions["r1"].Versions) != 1 {
		t.Fatal("关闭会签不得删除原始意见")
	}
}

func TestWithdrawRecalculatesAndDropsPassed(t *testing.T) {
	ts, st := newTestServer(t)
	if _, err := st.UpsertOpinion("i1", "r1", domain.DecisionApprove, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertOpinion("i1", "r2", domain.DecisionApprove, "b"); err != nil {
		t.Fatal(err)
	}
	if !domain.ComputeItem(mustItem(t, st, "i1")).Passed {
		t.Fatal("撤回前应处于通过")
	}

	r, body := doJSON(t, http.MethodPost, ts.URL+"/api/items/i1/opinions/r1/withdraw", "wd-1",
		map[string]string{"reason": "发现新问题"})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("withdraw status=%d", r.StatusCode)
	}
	summary := body["summary"].(map[string]any)
	if summary["passed"] == true {
		t.Fatal("撤回同意后不得维持通过状态")
	}

	it := mustItem(t, st, "i1")
	if len(it.Opinions["r1"].Versions) != 1 || !it.Opinions["r1"].Current.Withdrawn {
		t.Fatal("撤回必须保留历史版本")
	}
}

func TestSupplementOnlyAffectsTargetItem(t *testing.T) {
	ts, st := newTestServer(t)
	st.CreateItem("i2", "另一项", "其它内容")

	r, _ := doJSON(t, http.MethodPost, ts.URL+"/api/items/i1/supplements", "sup-1",
		map[string]string{"noteId": "n1", "author": "u1", "content": "补充许可证材料"})
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("supplement status=%d", r.StatusCode)
	}

	i1 := mustItem(t, st, "i1")
	i2 := mustItem(t, st, "i2")
	if len(i1.Supplements) != 1 || len(i2.Supplements) != 0 {
		t.Fatalf("补充说明越界: i1=%d i2=%d", len(i1.Supplements), len(i2.Supplements))
	}
}

func mustItem(t *testing.T, st *store.Store, id string) *domain.Item {
	t.Helper()
	it, err := st.GetItem(id)
	if err != nil {
		t.Fatal(err)
	}
	return it
}
