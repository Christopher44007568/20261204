package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"pubcheck/internal/exporter"
	"pubcheck/internal/httpapi"
	"pubcheck/internal/store"
)

func main() {
	cwd, _ := os.Getwd()
	exportDir := filepath.Join(cwd, "data", "exports")
	staticDir := filepath.Join(cwd, "web")
	if value := os.Getenv("PUBCHECK_EXPORT_DIR"); value != "" {
		exportDir = value
	}
	clock := func() time.Time { return time.Now().UTC() }
	st := store.New(clock, exporter.FileExporter{}, exportDir)
	api := httpapi.New(st, clock, staticDir)

	addr := ":8080"
	if value := os.Getenv("PUBCHECK_ADDR"); value != "" {
		addr = value
	}
	log.Printf("pubcheck listening on %s", addr)
	if err := http.ListenAndServe(addr, api.Handler()); err != nil {
		log.Fatal(err)
	}
}
