package api

import (
	"bytes"
	"embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"contractreview/internal/domain"
	"contractreview/internal/service"
	"contractreview/internal/store"
)

//go:embed testdata_web/*
var testWeb embed.FS

func newTestServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	svc := service.New(store.New(t.TempDir() + "/data.json"))
	srv := httptest.NewServer(New(svc, testWeb).Router())
	t.Cleanup(srv.Close)
	return srv, svc
}

func postJSON(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	res, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestHTTPCreateAndReadOnlyGuard(t *testing.T) {
	srv, _ := newTestServer(t)
	code, out := postJSON(t, srv.URL+"/api/contracts", map[string]any{
		"name": "接口测试合同", "type": domain.TypeService, "amount": 30000,
		"counterparty": "张某某", "counterpartyType": domain.PartyIndividual,
	})
	if code != http.StatusCreated {
		t.Fatalf("创建合同期望 201，实际 %d: %v", code, out)
	}
	task := out["task"].(map[string]any)
	taskID := task["id"].(string)

	// 终止
	code, out = postJSON(t, srv.URL+"/api/tasks/"+taskID+"/terminate", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("终止期望 200，实际 %d", code)
	}
	// 只读守卫返回 409
	code, _ = postJSON(t, srv.URL+"/api/tasks/"+taskID+"/start", map[string]any{})
	if code != http.StatusConflict {
		t.Fatalf("只读任务写操作期望 409，实际 %d", code)
	}
}

func TestHTTPValidationAndNotFound(t *testing.T) {
	srv, _ := newTestServer(t)
	code, _ := postJSON(t, srv.URL+"/api/contracts", map[string]any{
		"name": "x", "type": "bad-type", "amount": 1,
		"counterparty": "y", "counterpartyType": domain.PartyEnterprise,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("非法类型期望 400，实际 %d", code)
	}
	res, err := http.Get(srv.URL + "/api/tasks/NOPE")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("未知任务期望 404，实际 %d", res.StatusCode)
	}
}

func TestHTTPScenarioPreview(t *testing.T) {
	srv, _ := newTestServer(t)
	res, err := http.Get(srv.URL + "/api/scenarios/s2_finance_boundary")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("场景预览期望 200，实际 %d", res.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if _, ok := out["rule"]; !ok {
		t.Fatal("预览响应应包含 rule 规则结果")
	}
}
