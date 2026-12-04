// Package web wires the Go HTTP server: trusted host UI, the mapped
// content-package gateway, and the test/response-service API.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"offline-reader/internal/pack"
	"offline-reader/internal/responsesvc"
)

// Server holds all HTTP dependencies.
type Server struct {
	Pack    *pack.Pack
	Service *responsesvc.Service
	HostFS  fs.FS // rooted at the web/ directory
	Mux     *http.ServeMux
}

// New builds the router.
func New(p *pack.Pack, svc *responsesvc.Service, hostFS fs.FS) *Server {
	s := &Server{Pack: p, Service: svc, HostFS: hostFS, Mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	m := s.Mux
	m.HandleFunc("GET /", s.handleHostIndex)
	m.HandleFunc("GET /favicon.ico", s.handleFavicon)
	m.HandleFunc("GET /__host/{name...}", s.handleHostAsset)

	m.HandleFunc("GET /__api/health", s.handleHealth)
	m.HandleFunc("GET /__api/manifest", s.handleManifest)
	m.HandleFunc("GET /__api/reading/local", s.handleLocalResult)
	m.HandleFunc("GET /__api/reading/late", s.handleLateResult)

	m.HandleFunc("GET /__api/fault", s.handleFaultGet)
	m.HandleFunc("POST /__api/fault/arm", s.handleFaultArm)
	m.HandleFunc("POST /__api/fault/add", s.handleFaultAdd)
	m.HandleFunc("POST /__api/fault/reset", s.handleFaultReset)
	m.HandleFunc("POST /__api/fault/replay", s.handleFaultReplay)
	m.HandleFunc("POST /__api/fault/config", s.handleFaultConfig)
	m.HandleFunc("POST /__api/fault/demo-late-mismatch", s.handleDemoLateMismatch)

	m.HandleFunc("GET /__api/audit", s.handleAudit)

	m.HandleFunc("GET /__pack/page/{id}", s.handlePageRoute)
	m.HandleFunc("GET /__pack/m/{logical...}", s.handleMappedRoute)

	m.HandleFunc("GET /__api/", s.handleAPINotFound)
	m.HandleFunc("GET /__pack/", s.handlePackFallback)
}

// Handler returns the middleware-wrapped router.
func (s *Server) Handler() http.Handler {
	return securityHeaders(requestLog(s.Mux))
}

// ListenAndServe starts the server.
func (s *Server) ListenAndServe(addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("离线内容包阅读器监听 http://%s/ （内容包：%s）", addr, s.Pack.Dir)
	return srv.ListenAndServe()
}

// Shutdown gracefully stops the server.
func (s *Server) Shutdown(ctx context.Context) error {
	// ListenAndServe owns its server in main; this is a convenience no-op hook.
	return nil
}

func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/__pack/") || strings.HasPrefix(r.URL.Path, "/__api/") {
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "accelerometer=(), camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/__pack/") {
			w.Header().Set("Content-Security-Policy", packCSP)
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		} else if strings.HasPrefix(r.URL.Path, "/__host/") || r.URL.Path == "/" {
			w.Header().Set("Content-Security-Policy", hostCSP)
			w.Header().Set("X-Frame-Options", "DENY")
		}
		next.ServeHTTP(w, r)
	})
}

const packCSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'none'; object-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'self'"

// The host shell is fully trusted (all scripts are self-hosted modules and
// content is inserted via textContent/escaped templates); it sets dynamic
// progress-bar widths via CSSOM, so inline styles are allowed for the host
// only. Pack pages keep the strict style-src 'self' policy.
const hostCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'self'"

func (s *Server) handleHostIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.HostFS, "index.html")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "host_missing", "宿主页面缺失: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHostAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.PathValue("name"), "/")
	if name == "" || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.HostFS, name)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "host_asset_missing", "宿主资源不存在: "+name)
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(name))
	if strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".mjs") || strings.HasSuffix(name, ".css") {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "service": "offline-reader", "time": time.Now().UTC().Format(time.RFC3339),
		"pack": s.Pack.Manifest.ID, "pages": len(s.Pack.Manifest.Pages),
	})
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Pack.Public())
}

func (s *Server) handleLocalResult(w http.ResponseWriter, r *http.Request) {
	pageID := r.URL.Query().Get("page")
	res, err := s.Pack.LocalVerdict(pageID)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "unknown_page", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleLateResult(w http.ResponseWriter, r *http.Request) {
	pageID := r.URL.Query().Get("page")
	if _, ok := s.Pack.Page(pageID); !ok {
		writeJSONError(w, http.StatusNotFound, "unknown_page", "未知页面: "+pageID)
		return
	}
	v := s.Service.LateVerdict(pageID)
	status := http.StatusOK
	if v.Injected && v.HTTPStatus >= 400 {
		// The verdict body still describes the result; use 200 so the host
		// coordinator receives and compares the two results (the injected
		// failure is represented inside the verdict).
		status = http.StatusOK
	}
	writeJSON(w, status, v)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"events": s.Service.Audit()})
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	writeJSONError(w, http.StatusNotFound, "api_not_found", "未知 API 路径: "+r.URL.Path)
}

func (s *Server) handlePackFallback(w http.ResponseWriter, r *http.Request) {
	s.Service.RecordDeny("path:"+r.URL.Path, r.URL.Path, "包网关未匹配任何映射路由")
	writeJSONError(w, http.StatusNotFound, "unmapped_resource", "资源不在内容包映射范围内: "+r.URL.Path)
}

func (s *Server) handlePageRoute(w http.ResponseWriter, r *http.Request) {
	pageID := r.PathValue("id")
	pg, ok := s.Pack.Page(pageID)
	if !ok {
		s.Service.RecordDeny("page:"+pageID, r.URL.Path, "未知页面 ID")
		writeJSONError(w, http.StatusNotFound, "unknown_page", "目录中没有这个页面: "+pageID)
		return
	}
	target, _ := s.Pack.Resolve(pg.Logical)
	s.serveMapped(w, r, target, []string{"page:" + pageID, "logical:" + pg.Logical}, r.URL.Path)
}

func (s *Server) handleMappedRoute(w http.ResponseWriter, r *http.Request) {
	logical := pack.NormalizeLogical(r.PathValue("logical"))
	target, ok := s.Pack.Resolve(logical)
	if !ok {
		s.Service.RecordDeny("logical:"+logical, r.URL.Path, "逻辑资源不在 pack.json 映射表中")
		writeJSONError(w, http.StatusNotFound, "unmapped_resource", "未映射资源已阻止: "+logical)
		return
	}
	targetKeys := []string{"logical:" + logical}
	if pg, isPage := s.Pack.PageByLogical(logical); isPage {
		targetKeys = append(targetKeys, "page:"+pg.ID)
	} else if strings.HasPrefix(logical, "assets/") {
		targetKeys = append(targetKeys, "asset:"+logical)
	}
	s.serveMapped(w, r, target, targetKeys, r.URL.Path)
}

// serveMapped applies the fault service, verifies existence and writes the
// mapped bytes (with host bridge injection for HTML pages).
func (s *Server) serveMapped(w http.ResponseWriter, r *http.Request, t pack.Target, targetKeys []string, reqPath string) {
	if f := s.Service.FireAny(targetKeys, reqPath); f != nil {
		if f.DelayMS > 0 {
			select {
			case <-time.After(time.Duration(f.DelayMS) * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("X-Fault-Injected", "1")
		w.Header().Set("X-Fault-Target", f.Target)
		writeJSONError(w, f.Status, f.Code, f.Reason)
		return
	}
	if !t.Exists {
		s.Service.RecordDeny("missing:"+t.Logical, reqPath, "映射目标文件不存在: "+t.Disk)
		writeJSONError(w, http.StatusNotFound, "mapped_target_missing",
			"映射资源缺失，已停在当前页：逻辑键 "+t.Logical+" 的目标文件不存在")
		return
	}
	raw, err := readFile(t.Disk)
	if err != nil {
		s.Service.RecordDeny("read-error:"+t.Logical, reqPath, err.Error())
		writeJSONError(w, http.StatusNotFound, "mapped_target_unreadable", "映射资源不可读: "+err.Error())
		return
	}
	if t.IsHTML {
		base := "/__pack/m/" + path.Dir(t.Logical) + "/"
		raw = injectHostBridge(raw, base)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", contentTypeFor(t.Logical))
	}
	w.Header().Set("X-Mapped-Logical", t.Logical)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func injectHostBridge(html []byte, baseHref string) []byte {
	tag := []byte(`<base href="` + baseHref + `"><script src="/__host/bridge.js" defer></script>`)
	lower := bytes.ToLower(html)
	if idx := bytes.Index(lower, []byte("<head>")); idx >= 0 {
		pos := idx + len("<head>")
		out := make([]byte, 0, len(html)+len(tag))
		out = append(out, html[:pos]...)
		out = append(out, tag...)
		out = append(out, html[pos:]...)
		return out
	}
	if idx := bytes.Index(lower, []byte("<html")); idx >= 0 {
		if gt := bytes.IndexByte(html[idx:], '>'); gt >= 0 {
			pos := idx + gt + 1
			out := make([]byte, 0, len(html)+len(tag))
			out = append(out, html[:pos]...)
			out = append(out, tag...)
			out = append(out, html[pos:]...)
			return out
		}
	}
	return append(tag, html...)
}

func contentTypeFor(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	default:
		return "application/octet-stream"
	}
}

func readFile(p string) ([]byte, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, code, reason string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": map[string]any{"code": code, "status": status, "reason": reason}})
}
