package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testServer() *Server {
	static := http.NewServeMux()
	static.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>web</html>"))
			return
		}
		http.NotFound(w, r)
	})
	return New(static)
}

func postJSON(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthAndStatic(t *testing.T) {
	s := testServer()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("health body 异常: %s", rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	s.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "web") {
		t.Fatalf("静态首页未服务: code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if rec2.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("缺少 nosniff 安全头")
	}
}

func TestConvertSyncContract(t *testing.T) {
	s := testServer()
	html := `<h1>标题</h1><script>x()</script><p><a href="javascript:y()">链</a></p>
<ul><li>a</li></ul><table><tr><th>H</th></tr><tr><td>v</td></tr></table>
<pre><code>code &lt;x&gt;</code></pre><img src="/i.png" alt="i">`
	rec := postJSON(t, s.Handler(), "/api/convert", map[string]string{"html": html})
	if rec.Code != http.StatusOK {
		t.Fatalf("convert status = %d body=%s", rec.Code, rec.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["engine"] != "html2md-go-stub/1.0" {
		t.Fatalf("契约字段异常: %+v", result)
	}
	md, _ := result["markdown"].(string)
	for _, want := range []string{"# 标题", "- a", "| H |", "```", "![i](/i.png)", "code <x>"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown 缺少 %q\n%s", want, md)
		}
	}
	if strings.Contains(md, "javascript:") {
		t.Errorf("markdown 泄漏危险协议:\n%s", md)
	}
	dropped, _ := result["dropped"].([]any)
	if len(dropped) < 2 {
		t.Fatalf("丢弃记录应至少 2 条（script + 危险链接），得到 %d", len(dropped))
	}
	for _, item := range dropped {
		d := item.(map[string]any)
		if d["reasonCode"] == "" || d["reason"] == "" || d["path"] == "" || d["id"] == "" {
			t.Errorf("丢弃原因清单字段不完整: %+v", d)
		}
	}
	stats, _ := result["stats"].(map[string]any)
	if stats["droppedNodes"].(float64) != float64(len(dropped)) {
		t.Error("stats.droppedNodes 与记录数不一致")
	}
}

func TestConvertValidation(t *testing.T) {
	s := testServer()
	rec := postJSON(t, s.Handler(), "/api/convert", map[string]string{"html": "   "})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("空 html 应 400，得到 %d", rec.Code)
	}
	var errBody map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if errBody["error"] != "html_required" {
		t.Errorf("错误码异常: %+v", errBody)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/convert", strings.NewReader("{not-json"))
	req.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec2, req)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应 400，得到 %d", rec2.Code)
	}
}

func TestJobLifecycleDone(t *testing.T) {
	s := testServer()
	rec := postJSON(t, s.Handler(), "/api/convert/jobs", map[string]any{"html": "<h1>job</h1>", "delayMs": 20})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("创建作业应 202，得到 %d", rec.Code)
	}
	var created map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	jobID, _ := created["jobId"].(string)
	if jobID == "" {
		t.Fatal("缺少 jobId")
	}

	deadline := time.Now().Add(3 * time.Second)
	var snap jobSnapshot
	for time.Now().Before(deadline) {
		req := httptest.NewRequest(http.MethodGet, "/api/convert/jobs/"+jobID, nil)
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("查询作业状态码 %d", rr.Code)
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &snap)
		if snap.Status == "done" || snap.Status == "error" || snap.Status == "canceled" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if snap.Status != "done" || snap.Result == nil {
		t.Fatalf("作业应成功完成，status=%s result=%v error=%s", snap.Status, snap.Result != nil, snap.Error)
	}
	if !strings.Contains(snap.Result.Markdown, "# job") {
		t.Fatalf("作业结果 Markdown 异常: %q", snap.Result.Markdown)
	}
}

func TestJobCancel(t *testing.T) {
	s := testServer()
	rec := postJSON(t, s.Handler(), "/api/convert/jobs", map[string]any{"html": "<p>cancel me</p>", "delayMs": 2000})
	var created map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	jobID := created["jobId"].(string)

	cancelRec := postJSON(t, s.Handler(), "/api/convert/jobs/"+jobID+"/cancel", map[string]any{})
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("取消应 200，得到 %d", cancelRec.Code)
	}
	var cancelBody map[string]any
	_ = json.Unmarshal(cancelRec.Body.Bytes(), &cancelBody)
	if cancelBody["status"] != "canceled" {
		t.Fatalf("取消响应状态异常: %+v", cancelBody)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		req := httptest.NewRequest(http.MethodGet, "/api/convert/jobs/"+jobID, nil)
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		var snap jobSnapshot
		_ = json.Unmarshal(rr.Body.Bytes(), &snap)
		if snap.Status == "canceled" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("取消后作业未进入 canceled 终态")
}

func TestJobNotFound(t *testing.T) {
	s := testServer()
	req := httptest.NewRequest(http.MethodGet, "/api/convert/jobs/job_missing", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未知作业应 404，得到 %d", rec.Code)
	}
}
