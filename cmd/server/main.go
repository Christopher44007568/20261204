package main

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"

	"local-annotator/internal/api"
	"local-annotator/internal/store"
	"local-annotator/internal/webassets"
)

func main() {
	addr := ":" + envOr("PORT", "8080")
	dataPath := envOr("DATA_PATH", "data/excerpts.json")

	defaultDelay := 400 * time.Millisecond
	if raw := os.Getenv("RESPONSE_DELAY_MS"); raw != "" {
		if ms, err := time.ParseDuration(raw + "ms"); err == nil {
			defaultDelay = ms
		}
	}

	st, err := store.New(dataPath)
	if err != nil {
		log.Fatalf("初始化存储失败: %v", err)
	}

	manifestBytes, err := webassets.FS.ReadFile("web/pages/manifest.json")
	if err != nil {
		log.Fatalf("读取来源清单失败: %v", err)
	}

	srv := &api.Server{Store: st, ManifestBytes: manifestBytes}
	mux := http.NewServeMux()

	mux.Handle("GET /api/sources", http.HandlerFunc(srv.Manifest))
	mux.Handle("GET /api/excerpts", http.HandlerFunc(srv.ListExcerpts))
	mux.Handle("POST /api/excerpts", http.HandlerFunc(srv.CreateExcerpt))
	mux.Handle("PATCH /api/excerpts/{id}/status", http.HandlerFunc(srv.SetStatus))
	mux.Handle("PATCH /api/excerpts/{id}/note", http.HandlerFunc(srv.UpdateNote))
	mux.Handle("DELETE /api/excerpts/{id}", http.HandlerFunc(srv.DeleteExcerpt))
	mux.Handle("GET /api/export", http.HandlerFunc(srv.Export))

	apiMux := http.NewServeMux()
	apiMux.Handle("/api/", api.DelayMiddleware(defaultDelay)(mux))

	staticSub, err := fs.Sub(webassets.FS, "web")
	if err != nil {
		log.Fatal(err)
	}
	pagesSub, err := fs.Sub(webassets.FS, "web/pages")
	if err != nil {
		log.Fatal(err)
	}
	fileServer := http.FileServer(http.FS(staticSub))
	// 来源逻辑路径 /sources/... 映射到物理目录 web/pages/...
	// 并支持 ?version= 版本选择；其余静态资源走默认文件服务。
	apiMux.Handle("/sources/", http.StripPrefix("/sources/",
		srv.SourceHandler(http.FS(pagesSub))))
	apiMux.Handle("/", secureHeaders(fileServer))

	log.Printf("网页摘录标注器已启动：http://localhost%s （默认响应延迟 %s）", addr, defaultDelay)
	if err := http.ListenAndServe(addr, apiMux); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// secureHeaders 为静态资源附加安全响应头。页面隔离由前端 iframe 的
// sandbox 属性承担（allow-scripts 但不授予 same-origin），来源页面
// 脚本无法触达主应用；这里不设置全局 script-src 'none'，以免误伤
// 示例页面在其自身沙箱中的正常脚本。
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
