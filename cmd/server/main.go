package main

import (
	"log"
	"net/http"
	"os"

	"competitorresearch"
)

func main() {
	addr := os.Getenv("EVIDENCE_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	api := research.NewAPI(research.NewService())
	log.Printf("competitive research evidence service listening on %s", addr)
	if err := http.ListenAndServe(addr, api.Handler()); err != nil {
		log.Fatal(err)
	}
}
