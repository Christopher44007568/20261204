package main

import (
	"log"
	"net/http"
	"os"

	"publication-correction/internal/correction"
)

func main() {
	store := correction.NewStore()
	svc := correction.NewService(store)
	handler := NewHandler(svc)

	mux := http.NewServeMux()
	handler.Register(mux)

	webDir := os.Getenv("WEB_DIR")
	if webDir == "" {
		webDir = "web"
	}
	mux.Handle("GET /", http.FileServer(http.Dir(webDir)))

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("出版更正申请服务已启动: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
