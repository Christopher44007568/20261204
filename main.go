package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var webFiles embed.FS

const (
	maxUploadBytes = 8 << 20
	maxJSONBytes   = maxUploadBytes*3 + (64 << 10)
	cacheEntries   = 24
)

type inspectRequest struct {
	FileName string `json:"fileName"`
	SVG      string `json:"svg"`
	Key      string `json:"key,omitempty"`
}

type idempotencyEntry struct {
	ready    chan struct{}
	response *Inspection
	err      error
	created  time.Time
}

type appServer struct {
	mu       sync.Mutex
	inflight map[string]*idempotencyEntry
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "local listen address")
	flag.Parse()

	srv := &appServer{inflight: make(map[string]*idempotencyEntry)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/inspect", srv.handleInspect)
	mux.HandleFunc("GET /api/health", handleHealth)
	mux.HandleFunc("GET /", serveWeb)

	server := &http.Server{
		Addr:              *addr,
		Handler:           logRequests(securityHeaders(mux)),
		ReadHeaderTimeout: 8 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	log.Printf("SVG safety viewer listening on http://%s", *addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `{"status":"ok"}`)
}

func (s *appServer) handleInspect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	req, status, err := readInspectRequest(r)
	if err != nil {
		writeAPIError(w, status, "invalid_upload", err.Error())
		return
	}

	key := strings.TrimSpace(req.Key)
	if value := strings.TrimSpace(r.Header.Get("Idempotency-Key")); value != "" {
		key = value
	}
	if key == "" {
		sum := sha256.Sum256([]byte("svg-inspect-v1\x00" + req.FileName + "\x00" + req.SVG))
		key = "sha256:" + hex.EncodeToString(sum[:])
	}
	if len(key) > 160 {
		writeAPIError(w, http.StatusBadRequest, "invalid_idempotency_key", "幂等键过长")
		return
	}

	response, replayed, err := s.inspectOnce(r.Context(), key, req)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "inspection_failed", err.Error())
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replay", "true")
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *appServer) inspectOnce(ctx context.Context, key string, req inspectRequest) (*Inspection, bool, error) {
	s.mu.Lock()
	if entry, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-entry.ready:
			return entry.response, true, entry.err
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	}
	entry := &idempotencyEntry{ready: make(chan struct{}), created: time.Now()}
	s.inflight[key] = entry
	s.pruneLocked(key)
	s.mu.Unlock()

	response := InspectSVG(req.FileName, []byte(req.SVG))
	response.IdempotencyKey = key
	keyHash := sha256.Sum256([]byte(key))
	requestSuffix := hex.EncodeToString(keyHash[:])[:12]
	if response.Confirmed {
		response.RequestID = "req_" + requestSuffix
	} else {
		response.RequestID = "req_partial_" + requestSuffix
	}

	s.mu.Lock()
	entry.response = response
	close(entry.ready)
	s.pruneLocked(key)
	s.mu.Unlock()
	return response, false, nil
}

func (s *appServer) pruneLocked(keep string) {
	for len(s.inflight) > cacheEntries {
		oldestKey := ""
		var oldest time.Time
		for key, entry := range s.inflight {
			if key == keep {
				continue
			}
			select {
			case <-entry.ready:
				if oldestKey == "" || entry.created.Before(oldest) {
					oldestKey = key
					oldest = entry.created
				}
			default:
			}
		}
		if oldestKey == "" {
			return
		}
		delete(s.inflight, oldestKey)
	}
}

func readInspectRequest(r *http.Request) (inspectRequest, int, error) {
	contentType := r.Header.Get("Content-Type")
	mediaType, params, _ := mime.ParseMediaType(contentType)

	switch mediaType {
	case "application/json":
		return readJSONRequest(r)
	case "multipart/form-data":
		return readMultipartRequest(r, params)
	default:
		return inspectRequest{}, http.StatusUnsupportedMediaType, fmt.Errorf("请使用 multipart/form-data 或 application/json 上传 SVG")
	}
}

func readJSONRequest(r *http.Request) (inspectRequest, int, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBytes+1))
	if err != nil {
		return inspectRequest{}, http.StatusBadRequest, fmt.Errorf("读取上传内容失败")
	}
	if len(body) > maxJSONBytes {
		return inspectRequest{}, http.StatusRequestEntityTooLarge, fmt.Errorf("SVG 超过 8 MB 限制")
	}
	var req inspectRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return inspectRequest{}, http.StatusBadRequest, fmt.Errorf("JSON 请求格式无效")
	}
	if strings.TrimSpace(req.SVG) == "" {
		return inspectRequest{}, http.StatusBadRequest, fmt.Errorf("SVG 内容为空")
	}
	if len(req.SVG) > maxUploadBytes {
		return inspectRequest{}, http.StatusRequestEntityTooLarge, fmt.Errorf("SVG 超过 8 MB 限制")
	}
	if req.FileName == "" {
		req.FileName = "upload.svg"
	}
	return req, http.StatusOK, nil
}

func readMultipartRequest(r *http.Request, params map[string]string) (inspectRequest, int, error) {
	boundary := params["boundary"]
	if boundary == "" {
		return inspectRequest{}, http.StatusBadRequest, fmt.Errorf("multipart boundary 缺失")
	}
	reader := multipart.NewReader(io.LimitReader(r.Body, maxUploadBytes+(1<<20)), boundary)
	var req inspectRequest
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return inspectRequest{}, http.StatusBadRequest, fmt.Errorf("读取 multipart 上传失败")
		}
		name := part.FormName()
		if name != "file" && name != "svg" && name != "key" && name != "fileName" {
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 1<<20))
			_ = part.Close()
			continue
		}
		value, err := io.ReadAll(io.LimitReader(part, maxUploadBytes+1))
		_ = part.Close()
		if err != nil {
			return inspectRequest{}, http.StatusBadRequest, fmt.Errorf("读取上传字段失败")
		}
		switch name {
		case "file", "svg":
			if len(value) > maxUploadBytes {
				return inspectRequest{}, http.StatusRequestEntityTooLarge, fmt.Errorf("SVG 超过 8 MB 限制")
			}
			req.SVG = string(value)
			req.FileName = filepath.Base(part.FileName())
		case "key":
			req.Key = string(value)
		case "fileName":
			req.FileName = string(value)
		}
	}
	if strings.TrimSpace(req.SVG) == "" {
		return inspectRequest{}, http.StatusBadRequest, fmt.Errorf("SVG 内容为空")
	}
	if req.FileName == "" || req.FileName == "." {
		req.FileName = "upload.svg"
	}
	return req, http.StatusOK, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(value)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-src 'self' blob: data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func serveWeb(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	path = filepath.Clean(path)
	if strings.HasPrefix(path, ".") || strings.Contains(path, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := webFiles.ReadFile("web/" + path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch filepath.Ext(path) {
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}
