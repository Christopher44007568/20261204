package main

import (
	"embed"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"

	"pubintake/internal/pub"
)

//go:embed web
var webFS embed.FS

func main() {
	dataDir := envOr("DATA_DIR", "data")
	catalog := pub.DefaultCatalog()
	store, err := pub.NewStore(dataDir, catalog)
	if err != nil {
		log.Fatalf("初始化存储失败: %v", err)
	}

	staticSub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	staticHandler := http.FileServer(http.FS(staticSub))
	server := pub.NewServer(store, staticHandler)

	host := envOr("HOST", "127.0.0.1")
	port := os.Getenv("PORT")
	portExplicit := port != ""
	if !portExplicit {
		port = "8080"
	}
	ln, actualAddr, err := listenWithFallback(host, port, !portExplicit)
	if err != nil {
		log.Fatalf("无法监听端口（可通过 PORT 环境变量指定）: %v", err)
	}
	log.Printf("出版物投稿受理工作流服务已启动: http://%s/  (data=%s)", actualAddr, dataDir)
	if err := http.Serve(ln, server.Handler()); err != nil {
		log.Fatal(err)
	}
}

// listenWithFallback binds the requested address; when the default port was
// used and is busy, it tries a small set of local comparison ports so a
// local page-comparison session can always start.
func listenWithFallback(host, port string, allowFallback bool) (net.Listener, string, error) {
	candidates := []string{net.JoinHostPort(host, port)}
	if allowFallback {
		for _, fallbackPort := range []string{"18035", "18036", "18080"} {
			candidates = append(candidates, net.JoinHostPort(host, fallbackPort))
		}
	}
	var lastErr error
	for _, addr := range candidates {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, ln.Addr().String(), nil
		}
		lastErr = err
		log.Printf("监听 %s 失败: %v", addr, err)
	}
	return nil, "", lastErr
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
