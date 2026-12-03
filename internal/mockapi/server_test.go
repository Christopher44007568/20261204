package mockapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmptySampleHasExplicitStatus(t *testing.T) {
	sample := NewSample("tpl-123")
	if sample.Status != "ok" || sample.State != "clean" {
		t.Fatalf("状态必须明确，实际 status=%s state=%s", sample.Status, sample.State)
	}
	if sample.StatusCode != http.StatusOK {
		t.Fatalf("状态码应为 200，实际 %d", sample.StatusCode)
	}
	if sample.TotalIssues != 0 || sample.Remaining != 0 {
		t.Fatal("空结果样例的问题数必须为 0")
	}
	if len(sample.Issues) != 0 {
		t.Fatal("空结果样例的 issues 必须为空数组")
	}
	if !sample.Offline || sample.ExternalCalls != 0 {
		t.Fatal("mock 必须声明离线且外部调用数为 0")
	}
	if sample.TemplateID != "tpl-123" {
		t.Fatalf("模板 ID 透传错误: %s", sample.TemplateID)
	}
}

func TestScanEndpointReturnsEmptyResult(t *testing.T) {
	srv := httptest.NewServer(NewHandler())
	defer srv.Close()

	body := strings.NewReader(`{"template_id":"newsletter"}`)
	resp, err := http.Post(srv.URL+"/api/v1/templates/scan", "application/json", body)
	if err != nil {
		t.Fatalf("请求 mock 失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("期望 200，实际 %d", resp.StatusCode)
	}
	var got EmptySample
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.State != "clean" || got.TotalIssues != 0 {
		t.Fatalf("mock 应返回空结果样例，实际 %+v", got)
	}
	if got.ExternalCalls != 0 || !got.Offline {
		t.Fatal("响应必须明确无外部调用")
	}
}

func TestHealthAndEmptyEndpoints(t *testing.T) {
	srv := httptest.NewServer(NewHandler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz 期望 200，实际 %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp2, err := http.Get(srv.URL + "/api/v1/templates/scan/empty")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("empty 端点期望 200，实际 %d", resp2.StatusCode)
	}
}

func TestWrongMethodRejectedExplicitly(t *testing.T) {
	srv := httptest.NewServer(NewHandler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/templates/scan")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET 扫描端点应返回 405，实际 %d", resp.StatusCode)
	}
	var env map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatal(err)
	}
	if env["state"] != "rejected" || env["status"] != "error" {
		t.Fatalf("拒绝时状态也必须明确，实际 %+v", env)
	}
}
