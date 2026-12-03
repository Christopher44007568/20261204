package server

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"

	"countersign/internal/store"
)

//go:embed all:web_assets
var embeddedAssets embed.FS

// Server 持有存储与路由。
type Server struct {
	store *store.Store
	mux   *http.ServeMux
}

func New(st *store.Store) *Server {
	srv := &Server{store: st, mux: http.NewServeMux()}
	srv.routes()
	return srv
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

// writeJSON 统一 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": code, "message": msg})
}

// recordingWriter 捕获处理器输出，用于幂等缓存。
type recordingWriter struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (r *recordingWriter) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *recordingWriter) Write(p []byte) (int, error) {
	r.body = append(r.body, p...)
	return r.ResponseWriter.Write(p)
}

// StaticHandler 返回内嵌前端文件的 http.Handler。
func StaticHandler() http.Handler {
	sub, err := fs.Sub(embeddedAssets, "web_assets")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(sub))
}
