package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"

	"html2mdsafe/internal/server"
)

//go:embed web
var webFS embed.FS

func main() {
	host := envOr("HOST", "127.0.0.1")
	port := os.Getenv("PORT")
	if port == "" {
		port = "18017"
	}
	addr := host + ":" + port

	webSub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("加载前端资源失败: %v", err)
	}
	srv := server.New(http.FileServer(http.FS(webSub)))

	log.Printf("HTML 转 Markdown 安全转换器已启动: http://%s/  (接口桩 /api/convert)", addr)
	if err := http.ListenAndServe(addr, srv.Handler()); err != nil {
		log.Fatalf("服务退出: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
