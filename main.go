package main

import (
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	workers := flag.Int("workers", 4, "sanitizer worker pool size")
	timeout := flag.Duration("sanitize-timeout", 2*time.Second, "per-task sanitize timeout")
	flakyDelay := flag.Duration("flaky-delay", 3*time.Second, "simulated slow upstream delay")
	demo := flag.Bool("demo", false, "run the local isolation-queue demo and exit")
	flag.Parse()
	store := NewStore()
	sanitizer := NewSanitizer(*timeout, *flakyDelay, store.flakyShouldFail)
	queue := NewQueue(store, sanitizer)
	queue.Start(*workers)
	if *demo {
		RunDemo(store, queue)
		queue.Stop()
		return
	}
	srv := NewServer(store, queue)
	log.Printf("content isolation service listening on %s", *addr)
	if err := http.ListenAndServe(*addr, srv); err != nil {
		log.Fatal(err)
	}
}
