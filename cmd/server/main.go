package main

import (
	"log"
	"net/http"
	"os"

	"rollbackplan/internal/api"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("发布回滚预案服务启动于 %s", addr)
	log.Fatal(http.ListenAndServe(addr, api.NewServer()))
}
