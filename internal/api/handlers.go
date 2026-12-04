package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"rollbackplan/internal/plan"
)

func newPlanID(n int) string { return fmt.Sprintf("plan-%d", n) }

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	id, action := splitPath(r)
	if action != "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plans[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "plan not found"})
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleUpdate 更新预案：版本类型变化时自动调整模板并保留仍适用内容；
// 删除关键步骤或存在阻止性问题时拒绝提交。
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	id, action := splitPath(r)
	if action != "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	var next plan.Plan
	if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plans[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "plan not found"})
		return
	}
	filters := r.URL.Query().Get("filters")
	if next.ReleaseType != p.ReleaseType {
		plan.AdjustTemplate(&next, next.ReleaseType)
	}
	next.ID = p.ID
	issues := plan.Validate(&next)
	if plan.HasBlocking(issues) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"issues": issues})
		return
	}
	if err := s.engine.ApplyUpdate(p, &next, filters); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": p, "issues": issues})
}

// handleAction 处理 validate / run / sample 子动作。
func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	id, action := splitPath(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plans[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "plan not found"})
		return
	}
	switch action {
	case "validate":
		writeJSON(w, http.StatusOK, map[string]any{"issues": plan.Validate(p)})
	case "run":
		failAt := r.URL.Query().Get("failAt")
		filters := r.URL.Query().Get("filters")
		steps := s.engine.Run(p, failAt, filters)
		if steps == nil {
			writeJSON(w, http.StatusUnprocessableEntity,
				map[string]string{"error": "存在阻止提交的一致性问题"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"plan": p})
	case "sample":
		// 本地测试：返回空结果样例，可在本地重试。
		writeJSON(w, http.StatusOK, plan.EmptyResultSample(p.Version))
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown action"})
	}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"logs": s.engine.Logs})
}
