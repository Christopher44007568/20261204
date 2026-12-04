// Command plugin-perm-server serves the iframe plugin permission matrix:
// a Go local API for capability policy, export/import, review queue and the
// timeout-replay gateway, plus the embedded web console.
package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"pluginperm/internal/perm"
)

//go:embed web
var webAssets embed.FS

func main() {
	addr := os.Getenv("PERM_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8787"
	}

	store := perm.NewStore()
	api := perm.NewAPI(store)

	var webFS http.FileSystem
	if sub, err := fs.Sub(webAssets, "web"); err == nil {
		webFS = http.FS(sub)
	} else {
		// Fallback for unusual build layouts: serve ./web from disk.
		if _, statErr := os.Stat(filepath.Join("web", "index.html")); statErr == nil {
			webFS = http.Dir("web")
		}
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           api.Handler(webFS),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("iframe 插件权限矩阵已启动: http://%s", addr)
	log.Printf("API 健康检查: http://%s/api/health", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
