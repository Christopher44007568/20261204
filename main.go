package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"

	"ecr/internal/ecr"
)

//go:embed web
var webFS embed.FS

func main() {
	staticSub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	server := ecr.NewServer(ecr.DefaultConfig(), ecr.NewStore(),
		http.FileServer(http.FS(staticSub)))

	addr := ":" + envOr("PORT", "8080")
	log.Printf("工程变更申请分支表单服务已启动: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, server); err != nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
