package main

import (
	"log"
	"net/http"
	"os"

	"erg-service/internal/api"
	"erg-service/internal/version"
)

func main() {
	store := version.NewStore(nil)
	webDir := os.Getenv("ERG_WEB_DIR")
	if webDir == "" {
		webDir = "./web"
	}
	server := api.NewServer(store, webDir)

	addr := os.Getenv("ERG_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("external-resource-guard listening on %s", addr)
	if err := http.ListenAndServe(addr, server.Handler()); err != nil {
		log.Fatal(err)
	}
}
