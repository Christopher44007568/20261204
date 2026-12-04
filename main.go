// Command policycenter 启动“编辑内容嵌入策略中心”本地服务：
// 同时托管静态策略中心页面与 Go 数据模拟器 API。
//
// 运行：go run .            （默认 http://localhost:18088，可用 PORT 覆盖）
// 测试：go test ./...
package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	sim := NewSimulator()
	mux := buildMux(sim, staticDir())

	addr := ":" + envOr("PORT", "18088")
	log.Printf("编辑内容嵌入策略中心 + Go 数据模拟器已启动：http://localhost%s", addr)
	log.Printf("模拟器提供延迟响应，故障注入与延迟均只随当前请求生效")
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

// buildMux 装配 API 与静态前端；独立出来便于 httptest 全链路测试。
func buildMux(sim *Simulator, staticRoot string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", sim.handleHealth)
	mux.HandleFunc("GET /api/bootstrap", sim.handleBootstrap)
	mux.HandleFunc("POST /api/policy/operations", sim.handleOperation)
	mux.Handle("GET /", http.FileServer(http.Dir(staticRoot)))
	return mux
}

// staticDir 优先使用工作目录下的 static/，其次使用可执行文件旁的 static/，
// 保证 go run 与编译后二进制两种方式都能找到前端资源。
func staticDir() string {
	if info, err := os.Stat("static"); err == nil && info.IsDir() {
		return "static"
	}
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "static")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return "static"
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
