package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMuxStaticAssets(t *testing.T) {
	sim := NewSimulator()
	h := buildMux(sim, "static")
	srv := httptest.NewServer(h)
	defer srv.Close()

	for _, path := range []string{"/", "/app.js", "/styles.css"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s 状态 %d", path, resp.StatusCode)
		}
		if len(body) == 0 {
			t.Fatalf("GET %s 内容为空", path)
		}
	}

	idx, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Body.Close()
	b, _ := io.ReadAll(idx.Body)
	if !strings.Contains(string(b), "编辑内容嵌入策略中心") {
		t.Fatal("首页应包含策略中心标题")
	}
}
