package main

import (
	"flag"
	"log"
	"net/http"

	"procurement-compliance/internal/api"
	"procurement-compliance/internal/contract"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	staticDir := flag.String("static", "web", "前端静态文件目录，传空字符串可仅启动 API")
	flag.Parse()

	server := api.NewServer(contract.NewStore(), *staticDir)
	log.Printf("采购合规问卷服务已启动: http://localhost%s", *addr)
	if err := http.ListenAndServe(*addr, server.Handler()); err != nil {
		log.Fatalf("服务退出: %v", err)
	}
}
