// Command gateway runs the sandbox download approval data service and
// serves the static host/sandbox demo page.
package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"sandbox-download-gateway/internal/api"
	"sandbox-download-gateway/internal/policy"
)

func main() {
	addr := env("GATEWAY_ADDR", ":8080")
	upstreamLimit := envDuration("UPSTREAM_TIMEOUT", 500*time.Millisecond)

	cfg := policy.Config{
		AllowedMIMEs:   envSet("ALLOWED_MIMES", "application/pdf,image/png,image/jpeg,text/plain,application/zip"),
		MaxSizeBytes:   envInt64("MAX_DOWNLOAD_BYTES", 10*1024*1024),
		AllowedOrigins: envSet("ALLOWED_ORIGINS", "null"),
		RequireDigest:  env("REQUIRE_DIGEST", "true") == "true",
	}

	handler := api.InspectHandler{
		Policy:        cfg,
		Upstream:      api.SimulatedUpstream{},
		UpstreamLimit: upstreamLimit,
	}
	mux := api.NewMux(handler)

	webDir := env("WEB_DIR", "web")
	if fi, err := os.Stat(webDir); err == nil && fi.IsDir() {
		mux.Handle("GET /", http.FileServer(http.Dir(webDir)))
	}

	log.Printf("sandbox download gateway listening on %s (upstream budget %s)", addr, upstreamLimit)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			return parsed
		}
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

func envSet(key, fallback string) map[string]bool {
	raw := env(key, fallback)
	set := make(map[string]bool)
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			set[item] = true
		}
	}
	return set
}
