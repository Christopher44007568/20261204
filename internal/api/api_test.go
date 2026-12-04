package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"local-annotator/internal/store"
)

func TestDelayMiddlewareReconciliationHeaders(t *testing.T) {
	h := DelayMiddleware(30 * time.Millisecond)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/excerpts", nil)
	req.Header.Set("X-Request-Id", "req-trace-1")
	req.Header.Set("X-Delay-Ms", "25")
	rec := httptest.NewRecorder()
	start := time.Now()
	h.ServeHTTP(rec, req)
	elapsed := time.Since(start)

	if rec.Header().Get("X-Request-Id") != "req-trace-1" {
		t.Fatalf("请求 ID 未透传: %q", rec.Header().Get("X-Request-Id"))
	}
	if rec.Header().Get("X-Server-Delay-Ms") != "25" {
		t.Fatalf("延迟对账头错误: %q", rec.Header().Get("X-Server-Delay-Ms"))
	}
	if elapsed < 20*time.Millisecond {
		t.Fatalf("延迟未生效，耗时 %s", elapsed)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/excerpts", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Header().Get("X-Request-Id") == "" {
		t.Fatal("未携带请求 ID 时服务端应生成一个")
	}
}

func TestSanitizeStripsExecutableHTML(t *testing.T) {
	malicious := `安全文本<script>alert('xss')</script><img src=x onerror="alert(1)"> <a href="javascript:alert(1)">链接</a> 结尾`

	plain := safePlain(malicious)
	if strings.Contains(strings.ToLower(plain), "<script") ||
		strings.Contains(plain, "onerror") ||
		strings.Contains(strings.ToLower(plain), "javascript:") ||
		strings.Contains(plain, "<") || strings.Contains(plain, ">") {
		t.Fatalf("纯文本导出仍含可执行 HTML 形态: %q", plain)
	}
	if !strings.Contains(plain, "安全文本") || !strings.Contains(plain, "结尾") {
		t.Fatalf("净化不应破坏可见文本: %q", plain)
	}

	jsonSafe := safeJSONString(malicious)
	if strings.Contains(strings.ToLower(jsonSafe), "<script") {
		t.Fatalf("JSON 导出未剥离脚本: %q", jsonSafe)
	}
}

func TestExportEndpointsContainNoScripts(t *testing.T) {
	st, err := store.New(t.TempDir() + "/e.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Store: st, ManifestBytes: []byte("[]")}

	_, err = st.Create(store.Excerpt{
		Text:        `引文<script>alert(1)</script>正文 < 裸尖括号 > 结尾`,
		TitlePath:   "标题 <b>路径</b>",
		SourceID:    "handbook/alpha",
		SourcePath:  "/sources/handbook/alpha/index.html",
		SourceTitle: "产品手册",
	})
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	srv.Export(rec, httptest.NewRequest(http.MethodGet, "/api/export?format=txt", nil))
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("TXT 导出 MIME 错误: %s", ct)
	}
	body := rec.Body.String()
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Fatalf("TXT 导出包含脚本: %s", body)
	}

	rec2 := httptest.NewRecorder()
	srv.Export(rec2, httptest.NewRequest(http.MethodGet, "/api/export", nil))
	if ct := rec2.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("JSON 导出 MIME 错误: %s", ct)
	}
	jsonBody := rec2.Body.String()
	if strings.Contains(strings.ToLower(jsonBody), "<script") ||
		strings.Contains(jsonBody, "<") || strings.Contains(jsonBody, ">") {
		t.Fatalf("JSON 导出未转义尖括号或仍含脚本: %s", jsonBody)
	}
}
