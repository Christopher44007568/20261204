// Package api 提供外部图片阻断预览器的受控响应服务。
package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"erg-service/internal/version"
)

// ExternalImage 是服务返回的受控样例条目。
type ExternalImage struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Domain   string `json:"domain"`
	Type     string `json:"type"`
	Kind     string `json:"kind"`
	Blocked  bool   `json:"blocked"`
	Provider string `json:"provider"`
}

// SampleResponse 区分“请求成功但零结果”与“请求失败”两种情况。
type SampleResponse struct {
	Status  string          `json:"status"` // ok | empty | error
	Query   string          `json:"query,omitempty"`
	Count   int             `json:"count"`
	Items   []ExternalImage `json:"items"`
	Message string          `json:"message,omitempty"`
}

type Server struct {
	mux    *http.ServeMux
	store  *version.Store
	sample []ExternalImage
	webDir string
}

func NewServer(store *version.Store, webDir string) *Server {
	server := &Server{
		mux:    http.NewServeMux(),
		store:  store,
		sample: controlledSample(),
		webDir: webDir,
	}
	server.routes()
	return server
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/sample", s.handleSample)
	s.mux.HandleFunc("GET /api/external-resource", s.handleExternalResource)
	s.mux.HandleFunc("GET /api/version/records", s.handleListRecords)
	s.mux.HandleFunc("POST /api/version/records", s.handlePutRecord)
	s.mux.HandleFunc("DELETE /api/version/records/{key}", s.handleDeleteRecord)
	s.mux.HandleFunc("POST /api/version/checkpoints", s.handleAddCheckpoint)
	s.mux.HandleFunc("GET /api/version/checkpoints", s.handleListCheckpoints)
	s.mux.HandleFunc("POST /api/version/rollback/{id}", s.handleRollback)
	s.mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	if s.webDir != "" {
		if _, err := os.Stat(s.webDir); err == nil {
			fileServer := http.FileServer(http.Dir(s.webDir))
			s.mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// 防御纵深：即使 HTML 中残留远程引用，浏览器也不会发起外部连接。
				w.Header().Set("Content-Security-Policy",
					"default-src 'none'; img-src 'self' data: about:; "+
						"font-src 'self' data: about:; style-src 'self' 'unsafe-inline'; "+
						"script-src 'self'; connect-src 'self'; media-src 'self' data: about:;")
				fileServer.ServeHTTP(w, r)
			}))
		}
	}
}

func controlledSample() []ExternalImage {
	return []ExternalImage{
		{ID: "img-1", URL: "https://img.example.com/photo.png", Domain: "img.example.com", Type: "image", Kind: "remote-image", Blocked: true, Provider: "sample-cdn"},
		{ID: "font-1", URL: "https://fonts.example.org/icon.woff2", Domain: "fonts.example.org", Type: "font", Kind: "remote-font", Blocked: true, Provider: "sample-fonts"},
		{ID: "bg-1", URL: "https://cdn.example.net/background.jpg", Domain: "cdn.example.net", Type: "background", Kind: "remote-background", Blocked: true, Provider: "sample-cdn"},
	}
}

// handleSample 通过查询参数模拟三种受控情形：
//   - fail=1：请求失败，返回 502，status=error；
//   - empty=1 或未匹配 query：请求成功但零结果，status=empty；
//   - 其他：返回固定样例，status=ok。
func (s *Server) handleSample(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Get("fail") == "1" {
		writeJSON(w, http.StatusBadGateway, SampleResponse{
			Status:  "error",
			Message: "upstream request failed (controlled failure)",
		})
		return
	}

	filter := query.Get("type")
	keyword := query.Get("q")
	items := make([]ExternalImage, 0, len(s.sample))
	for _, item := range s.sample {
		if filter != "" && item.Type != filter {
			continue
		}
		if keyword != "" && !strings.Contains(item.URL, keyword) &&
			!strings.Contains(item.Domain, keyword) {
			continue
		}
		items = append(items, item)
	}

	if query.Get("empty") == "1" || len(items) == 0 {
		writeJSON(w, http.StatusOK, SampleResponse{
			Status:  "empty",
			Query:   keyword,
			Count:   0,
			Items:   []ExternalImage{},
			Message: "request succeeded but no external resources were found",
		})
		return
	}
	writeJSON(w, http.StatusOK, SampleResponse{
		Status: "ok",
		Count:  len(items),
		Items:  items,
	})
}

// handleExternalResource 模拟单个被阻断资源的受控取数：
// fail=1 返回 502，便于前端验证“失败不擦除来源”。
func (s *Server) handleExternalResource(w http.ResponseWriter, r *http.Request) {
	resourceURL := r.URL.Query().Get("url")
	if resourceURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"status": "error", "message": "missing url parameter",
		})
		return
	}
	if r.URL.Query().Get("fail") == "1" {
		writeJSON(w, http.StatusBadGateway, map[string]string{
			"status": "error", "message": "controlled fetch failure", "url": resourceURL,
		})
		return
	}
	domain := "unknown"
	if parsed, err := http.NewRequest(http.MethodGet, resourceURL, nil); err == nil {
		domain = parsed.URL.Host
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"url":       resourceURL,
		"domain":    domain,
		"fetchedAt": time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleListRecords(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"records": s.store.List(),
	})
}

type putRecordRequest struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (s *Server) handlePutRecord(w http.ResponseWriter, r *http.Request) {
	var body putRecordRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"status": "error", "message": "key and value are required",
		})
		return
	}
	record := s.store.Put(body.Key, body.Value)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "record": record})
}

func (s *Server) handleDeleteRecord(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	record, err := s.store.Delete(key)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"status": "error", "message": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "record": record})
}

type checkpointRequest struct {
	ID   string `json:"id"`
	Note string `json:"note"`
}

func (s *Server) handleAddCheckpoint(w http.ResponseWriter, r *http.Request) {
	var body checkpointRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"status": "error", "message": "checkpoint id is required",
		})
		return
	}
	checkpoint := s.store.AddCheckpoint(body.ID, body.Note)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "checkpoint": checkpoint})
}

func (s *Server) handleListCheckpoints(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"checkpoints": s.store.Checkpoints(),
	})
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	result, err := s.store.Rollback(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"status": "error", "message": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "rollback": result, "records": s.store.List(),
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
