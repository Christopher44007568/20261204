package main

import (
	"embed"
	"flag"
	"log"
	"net/http"
	"time"

	"contractreview/internal/api"
	"contractreview/internal/service"
	"contractreview/internal/store"
)

//go:embed all:web
var webFS embed.FS

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	dataPath := flag.String("data", "data/contract-review.json", "JSON 持久化文件路径")
	flag.Parse()

	st := store.New(*dataPath)
	svc := service.New(st)
	handler := api.New(svc, webFS)

	server := &http.Server{
		Addr:              *addr,
		Handler:           handler.Router(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("合同受理审查服务已启动: http://localhost%s", *addr)
	log.Printf("持久化文件: %s", *dataPath)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
