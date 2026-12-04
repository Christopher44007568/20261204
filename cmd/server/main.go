package main

import (
	"log"
	"net/http"
	"os"

	"embedmediator/internal/api"
	"embedmediator/internal/embedgroup"
	"embedmediator/internal/mediator"
	"embedmediator/internal/web"
)

func main() {
	broker := mediator.New()
	group := embedgroup.New()

	mux := http.NewServeMux()
	api.New(broker, group).Routes(mux)
	mux.Handle("GET /", http.FileServerFS(web.StaticFS()))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	log.Printf("embed mediator listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
