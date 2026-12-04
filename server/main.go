// Command server 是 URL 跳转策略验证器的本地服务：
// 1) 托管 web/ 下的原生前端；2) 提供 Go 请求代理（离线/超时/成功 + 回放）。
// 用法：go run ./server （默认 127.0.0.1:8791，可用 ADDR 或 PORT 覆盖）。
package main

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
)

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// webDir 兼容从仓库根目录（go run ./server）或 server/ 目录启动。
func webDir() string {
	candidates := []string{"web", "../web", "./web"}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(exeDir, "web"), filepath.Join(exeDir, "..", "web"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(filepath.Join(candidate, "index.html")); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return "web"
}

func listenAddr() string {
	if addr := os.Getenv("ADDR"); addr != "" {
		return addr
	}
	if port := os.Getenv("PORT"); port != "" {
		return "127.0.0.1:" + port
	}
	return "127.0.0.1:8791"
}

// newMux 组装全部路由；upstreamBase 指向本服务的跳转接口上游。
func newMux(upstreamBase string, rec *Recorder) http.Handler {
	mux := http.NewServeMux()
	proxy := NewProxyHandler(upstreamBase, rec)

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"service": "url-redirect-policy-validator",
			"proxy":   "go-request-proxy",
		})
	})
	mux.HandleFunc("GET /api/proxy/upstream", HandleUpstream)
	mux.HandleFunc("POST /api/proxy/request", proxy.HandleRequest)
	mux.HandleFunc("POST /api/proxy/replay", proxy.HandleReplay)
	mux.HandleFunc("GET /api/proxy/records", proxy.HandleRecords)

	mux.Handle("GET /", http.FileServer(http.Dir(webDir())))
	return mux
}

func main() {
	addr := listenAddr()
	rec := NewRecorder()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		// 默认端口被同机其他服务占用时，回退到随机空闲端口并打印 SERVER_URL。
		log.Printf("在 %s 监听失败：%v；回退到随机空闲端口", addr, err)
		listener, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
	}
	actual := listener.Addr().String()
	mux := newMux("http://"+actual+"/api/proxy/upstream", rec)

	log.Printf("SERVER_URL=http://%s", actual)
	log.Printf("URL 跳转策略验证器 listening on http://%s", actual)
	log.Printf("Go 请求代理上游: http://%s/api/proxy/upstream", actual)
	log.Fatal(http.Serve(listener, mux))
}
