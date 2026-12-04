package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"rollbackplan/internal/plan"
)

// Server 提供发布回滚预案的 HTTP 接口。
type Server struct {
	mu     sync.Mutex
	plans  map[string]*plan.Plan
	engine *plan.Engine
	nextID int
	mux    *http.ServeMux
}

func NewServer() *Server {
	s := &Server{
		plans:  map[string]*plan.Plan{},
		engine: &plan.Engine{},
		mux:    http.NewServeMux(),
	}
	s.mux.HandleFunc("GET /api/template", s.handleTemplate)
	s.mux.HandleFunc("POST /api/plans", s.handleCreate)
	s.mux.HandleFunc("GET /api/plans/", s.handlePlan)
	s.mux.HandleFunc("PUT /api/plans/", s.handleUpdate)
	s.mux.HandleFunc("POST /api/plans/", s.handleAction)
	s.mux.HandleFunc("GET /api/logs", s.handleLogs)
	s.mux.Handle("/", http.FileServer(http.Dir("web")))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleTemplate(w http.ResponseWriter, r *http.Request) {
	rt := plan.ReleaseType(r.URL.Query().Get("type"))
	writeJSON(w, http.StatusOK, map[string]any{"steps": plan.TemplateFor(rt)})
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var p plan.Plan
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	p.ID = newPlanID(s.nextID)
	if len(p.Steps) == 0 {
		p.Steps = plan.TemplateFor(p.ReleaseType)
	}
	s.plans[p.ID] = &p
	writeJSON(w, http.StatusCreated, &p)
}

// splitPath 解析 /api/plans/{id}[/action]。
func splitPath(r *http.Request) (string, string) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/plans/")
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return parts[0], ""
}
