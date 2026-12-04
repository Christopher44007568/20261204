package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"sync"
)

// 样例接口：内容清洗前后差异审阅器的后台。
// 提供内容版本、提交审阅结果（可能失败）等接口。

type store struct {
	mu      sync.Mutex
	version int
	html    string
}

const sampleHTML = `<h1>周报</h1>
<p class="intro" style="color:red" onclick="hack()">本周进展 <b>良好</b></p>
<script>alert(1)</script>
<p>详情见 <a href="javascript:steal()">这个链接</a> 与 <a href="https://example.com/a">官网</a></p>
<iframe src="https://evil.example/x"></iframe>
<ul><li data-track="1">条目一</li><li>条目二</li></ul>
<img src="https://example.com/p.png" alt="图" onerror="boom()">
<p>结尾</p>`

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()
	s := &store{version: 1, html: sampleHTML}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/content", s.getContent)
	mux.HandleFunc("GET /api/version", s.getVersion)
	mux.HandleFunc("POST /api/content", s.postContent)
	mux.HandleFunc("POST /api/review/submit", s.submitReview)
	mux.Handle("/", http.FileServer(http.Dir("web")))
	log.Printf("listening on http://localhost%s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *store) getContent(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"version": s.version, "html": s.html})
}

func (s *store) getVersion(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"version": s.version})
}

// submitReview 接收最终提交。baseVersion 过期返回 409；
// ?fail=1 强制返回 500，用于本地测试失败响应不改变页面选择。
func (s *store) submitReview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BaseVersion int    `json:"baseVersion"`
		HTML        string `json:"html"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	if r.URL.Query().Get("fail") == "1" {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "simulated failure"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if body.BaseVersion != s.version {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":   "stale base version",
			"version": s.version,
		})
		return
	}
	s.html = body.HTML
	s.version++
	writeJSON(w, http.StatusOK, map[string]any{"version": s.version})
}

// postContent 模拟后台发布新版本正文。
func (s *store) postContent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		HTML string `json:"html"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.HTML == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	s.mu.Lock()
	s.html = body.HTML
	s.version++
	v := s.version
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"version": v})
}
