// Command ipb-bench starts the local iframe plugin message protocol test
// bench. The Go process only serves the web UI plus read-only protocol
// samples and timeout records; all protocol adjudication happens in the
// browser frontend against a sandboxed iframe peer.
//
// Run from the repository root:
//
//	go run .
//
// Then open http://127.0.0.1:18014/
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"strings"

	"ipbbench/internal/server"
)

func resolveAddr() string {
	addr := flag.String("addr", "", "listen address (default 127.0.0.1:18014; env BENCH_ADDR or PORT override)")
	flag.Parse()
	if *addr != "" {
		return *addr
	}
	if env := strings.TrimSpace(os.Getenv("BENCH_ADDR")); env != "" {
		return env
	}
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		if strings.HasPrefix(port, ":") || strings.Contains(port, ":") {
			return port
		}
		return "127.0.0.1:" + port
	}
	return "127.0.0.1:18014"
}

func main() {
	addr := resolveAddr()
	srv := &http.Server{Addr: addr, Handler: server.New().Handler()}
	log.Printf("iframe 插件消息协议测试台已启动: http://%s/", addr)
	log.Printf("Go 数据服务: /api/protocol/samples 与 /api/protocol/timeout-records（仅样例与记录）")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
