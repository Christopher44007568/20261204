package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"
)

func main() {
	store := NewImportStore()
	srv := NewServer(store)

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	mux := srv.routes()
	// Serve the static frontend alongside the API.
	mux.Handle("/", http.FileServer(http.Dir("web")))

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Periodically sweep expired import requests.
	stopSweep := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				store.Sweep()
			case <-stopSweep:
				return
			}
		}
	}()

	go func() {
		log.Printf("theme importer listening on http://localhost%s", httpSrv.Addr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
	close(stopSweep)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
