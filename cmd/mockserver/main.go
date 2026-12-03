package main

import (
	"log"
	"net/http"
	"os"

	"a11yremediation/internal/httpapi"
	"a11yremediation/internal/remediation"
)

func main() {
	addr := os.Getenv("MOCK_SERVER_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	svc := remediation.NewService()
	server := httpapi.NewServer(svc, httpapi.NewFaultPolicy())
	log.Printf("accessibility remediation mock server listening on %s", addr)
	if err := http.ListenAndServe(addr, server.Handler()); err != nil {
		log.Fatalf("mock server stopped: %v", err)
	}
}
