package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed web/*
var webFiles embed.FS

const (
	maxSourceBytes = 512 << 10
	proxyTimeout   = 4 * time.Second
)

type app struct {
	fragments *fragmentCache
}

type previewRequest struct {
	Source       string `json:"source"`
	Revision     string `json:"revision,omitempty"`
	PreviousHash string `json:"previousHash,omitempty"`
	ClientSentAt int64  `json:"clientSentAt,omitempty"`
}

type previewResponse struct {
	RequestID  string         `json:"requestId"`
	Revision   string         `json:"revision"`
	SourceHash string         `json:"sourceHash"`
	HTML       string         `json:"html"`
	Findings   []finding      `json:"findings"`
	Sources    resultSources  `json:"sources"`
	Scan       scanSummary    `json:"scan"`
	Timings    requestTimings `json:"timings"`
	Proxy      proxySummary   `json:"proxy"`
}

type resultSources struct {
	Original  string `json:"original"`
	Sanitized string `json:"sanitized"`
}

type scanSummary struct {
	Mode         string           `json:"mode"`
	TotalBlocks  int              `json:"totalBlocks"`
	ReusedBlocks int              `json:"reusedBlocks"`
	Rescanned    int              `json:"rescanned"`
	Fragments    []fragmentStatus `json:"fragments"`
}

type fragmentStatus struct {
	Index   int    `json:"index"`
	Kind    string `json:"kind"`
	Hash    string `json:"hash"`
	Status  string `json:"status"`
	Summary string `json:"summary,omitempty"`
}

type requestTimings struct {
	QueueMs     int64 `json:"queueMs"`
	RenderMs    int64 `json:"renderMs"`
	ProxyMs     int64 `json:"proxyMs"`
	TotalMs     int64 `json:"totalMs"`
	TimeoutMs   int64 `json:"timeoutMs"`
	ClientClock int64 `json:"clientClockMs,omitempty"`
}

type proxySummary struct {
	RequestID string `json:"requestId"`
	Endpoint  string `json:"endpoint"`
	Method    string `json:"method"`
	TimeoutMS int64  `json:"timeoutMs"`
}

type errorResponse struct {
	Error     string `json:"error"`
	RequestID string `json:"requestId"`
}

func main() {
	listenAddr := os.Getenv("ADDR")
	if listenAddr == "" {
		port := os.Getenv("PORT")
		if port == "" {
			port = "8080"
		}
		listenAddr = ":" + port
	}

	a := &app{fragments: newFragmentCache(2048)}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", a.handleHealth)
	mux.HandleFunc("/api/samples", a.handleSamples)
	mux.HandleFunc("/api/preview", a.handlePreview)
	webRoot, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/", http.FileServer(http.FS(webRoot)))

	server := &http.Server{
		Addr:              listenAddr,
		Handler:           securityHeaders(requestLog(mux)),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       8 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("Markdown safe preview listening on http://localhost%s", listenAddr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func (a *app) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"service":   "markdown-safe-preview",
		"timeoutMs": proxyTimeout.Milliseconds(),
		"time":      time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (a *app) handleSamples(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"samples":   attackSamples(),
		"timeoutMs": proxyTimeout.Milliseconds(),
	})
}

func (a *app) handlePreview(w http.ResponseWriter, r *http.Request) {
	requestID := requestIDFromContext(r.Context())
	start := time.Now()
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed", RequestID: requestID})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSourceBytes+(64<<10))
	defer r.Body.Close()

	var req previewRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		status := http.StatusBadRequest
		message := "invalid JSON body"
		if strings.Contains(err.Error(), "request body too large") {
			status = http.StatusRequestEntityTooLarge
			message = "source exceeds 512 KiB limit"
		}
		writeJSON(w, status, errorResponse{Error: message, RequestID: requestID})
		return
	}
	if strings.TrimSpace(req.Source) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "source is required", RequestID: requestID})
		return
	}
	if len(req.Source) > maxSourceBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{
			Error: "source exceeds 512 KiB limit", RequestID: requestID,
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), proxyTimeout)
	defer cancel()
	renderStart := time.Now()
	result, err := a.fragments.render(ctx, req.Source)
	renderMs := time.Since(renderStart).Milliseconds()
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		writeJSON(w, status, errorResponse{Error: err.Error(), RequestID: requestID})
		return
	}

	totalMs := time.Since(start).Milliseconds()
	sourceHash := result.SourceHash
	scanMode := "full"
	if req.PreviousHash != "" {
		scanMode = "incremental"
	}
	if req.Revision == "" {
		req.Revision = requestID
	}
	response := previewResponse{
		RequestID:  requestID,
		Revision:   req.Revision,
		SourceHash: sourceHash,
		HTML:       result.HTML,
		Findings:   result.Findings,
		Sources: resultSources{
			Original:  req.Source,
			Sanitized: result.Sanitized,
		},
		Scan: scanSummary{
			Mode:         scanMode,
			TotalBlocks:  len(result.Fragments),
			ReusedBlocks: result.ReusedBlocks,
			Rescanned:    len(result.Fragments) - result.ReusedBlocks,
			Fragments:    result.Fragments,
		},
		Timings: requestTimings{
			QueueMs:     0,
			RenderMs:    renderMs,
			ProxyMs:     totalMs,
			TotalMs:     totalMs,
			TimeoutMs:   proxyTimeout.Milliseconds(),
			ClientClock: req.ClientSentAt,
		},
		Proxy: proxySummary{
			RequestID: requestID,
			Endpoint:  "/api/preview",
			Method:    http.MethodPost,
			TimeoutMS: proxyTimeout.Milliseconds(),
		},
	}
	w.Header().Set("X-Request-Id", requestID)
	w.Header().Set("X-Preview-Duration-Ms", strconv.FormatInt(totalMs, 10))
	writeJSON(w, http.StatusOK, response)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; "+
				"font-src https://fonts.gstatic.com; img-src 'self' data:; connect-src 'self'; "+
				"frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := newRequestID()
		ctx := context.WithValue(r.Context(), requestIDKey{}, requestID)
		start := time.Now()
		defer func() {
			log.Printf("%s %s rid=%s duration=%s", r.Method, r.URL.Path, requestID, time.Since(start))
		}()
		w.Header().Set("X-Request-Id", requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type requestIDKey struct{}

func requestIDFromContext(ctx context.Context) string {
	if value, ok := ctx.Value(requestIDKey{}).(string); ok {
		return value
	}
	return newRequestID()
}

func newRequestID() string {
	var bytes [8]byte
	if _, err := io.ReadFull(rand.Reader, bytes[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(bytes[:])
}
