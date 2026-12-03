package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"fundscreen/internal/recproxy"
	"fundscreen/internal/screening"
	"fundscreen/internal/webapi"
)

func main() {
	upstreamAddr := flag.String("upstream-addr", "127.0.0.1:8081", "upstream eligibility API address")
	proxyAddr := flag.String("proxy-addr", "127.0.0.1:8080", "recording proxy address")
	replayDir := flag.String("replay-dir", "data/replay", "directory for JSONL replay logs")
	flag.Parse()

	store := screening.NewStore()
	registry := screening.NewRegistry()
	svc := screening.NewService(store, registry, time.Now)

	sink, err := recproxy.OpenJSONLSink(*replayDir)
	if err != nil {
		log.Fatalf("open replay sink: %v", err)
	}
	defer sink.Close()

	upstreamURL, _ := url.Parse("http://" + *upstreamAddr)
	proxy := recproxy.NewProxy(upstreamURL, recproxy.NewRecorder(sink))
	handler := webapi.New(svc, proxy)

	upstreamMux := http.NewServeMux()
	handler.Routes(upstreamMux)
	handler.RegisterPage(upstreamMux)

	proxyMux := http.NewServeMux()
	proxyMux.Handle("/", proxy)

	upstreamServer := &http.Server{Addr: *upstreamAddr, Handler: upstreamMux}
	proxyServer := &http.Server{Addr: *proxyAddr, Handler: proxyMux}

	go mustServe("upstream", upstreamServer)
	go mustServe("recording-proxy", proxyServer)
	log.Printf("fundscreen upstream on http://%s (UI: /ui/applications/{id}); recording proxy on http://%s", *upstreamAddr, *proxyAddr)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = upstreamServer.Shutdown(ctx)
	_ = proxyServer.Shutdown(ctx)
}

func mustServe(name string, server *http.Server) {
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("%s server failed: %v", name, err)
	}
}
