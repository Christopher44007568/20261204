package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"a11yremediation/internal/remediation"
)

// FaultPolicy 控制 mock server 的故障注入。
// FailNext 让接下来的第 N 次匹配请求返回 503（可重试），用于验证客户端重试与明确状态。
type FaultPolicy struct {
	mu              sync.Mutex
	failRemaining   map[string]int
	requestCounters map[string]int
}

// NewFaultPolicy 创建故障策略。
func NewFaultPolicy() *FaultPolicy {
	return &FaultPolicy{
		failRemaining:   map[string]int{},
		requestCounters: map[string]int{},
	}
}

// InjectFailures 让某方法+路径前缀在接下来的 count 次请求中失败。
func (f *FaultPolicy) InjectFailures(method, pathPrefix string, count int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failRemaining[f.key(method, pathPrefix)] = count
}

// ShouldFail 判断并消耗一次故障配额。
func (f *FaultPolicy) ShouldFail(method, path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := f.matchKey(method, path)
	if key == "" {
		return false
	}
	f.requestCounters[key]++
	if f.failRemaining[key] > 0 {
		f.failRemaining[key]--
		return true
	}
	return false
}

func (f *FaultPolicy) key(method, pathPrefix string) string { return method + " " + pathPrefix }

func (f *FaultPolicy) matchKey(method, path string) string {
	for prefix := range f.failRemaining {
		parts := strings.SplitN(prefix, " ", 2)
		if len(parts) == 2 && parts[0] == method && strings.HasPrefix(path, parts[1]) {
			return prefix
		}
	}
	return ""
}

// Reset 清空故障注入与计数。
func (f *FaultPolicy) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failRemaining = map[string]int{}
	f.requestCounters = map[string]int{}
}

// Server 是无障碍整改计划模块的 mock HTTP server。
type Server struct {
	svc    *remediation.Service
	faults *FaultPolicy
	mux    *http.ServeMux
}

// NewServer 创建 mock server。
func NewServer(svc *remediation.Service, faults *FaultPolicy) *Server {
	if faults == nil {
		faults = NewFaultPolicy()
	}
	s := &Server{svc: svc, faults: faults, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler 返回 HTTP handler。
func (s *Server) Handler() http.Handler { return s.mux }

// Faults 暴露故障策略，测试中可动态注入。
func (s *Server) Faults() *FaultPolicy { return s.faults }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/findings", s.handleListFindings)
	s.mux.HandleFunc("POST /api/v1/findings", s.handleCreateFinding)
	s.mux.HandleFunc("GET /api/v1/findings/groups", s.handleGroups)
	s.mux.HandleFunc("GET /api/v1/plans", s.handleListPlans)
	s.mux.HandleFunc("POST /api/v1/plans", s.handleCreatePlan)
	s.mux.HandleFunc("GET /api/v1/plans/{id}", s.handleGetPlan)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/items", s.handleAttach)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/items/{itemId}/steps", s.handleAddStep)
	s.mux.HandleFunc("PUT /api/v1/plans/{id}/items/{itemId}/steps/{stepId}", s.handleUpdateStep)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/items/{itemId}/evidence", s.handleAddEvidence)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/items/{itemId}/reviews", s.handleReview)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/phase-review", s.handlePhaseReview)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/advance", s.handleAdvance)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/close", s.handleClose)
	s.mux.HandleFunc("DELETE /api/v1/evidence/{evidenceId}", s.handleRemoveEvidence)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/history", s.handleHistory)
}

func (s *Server) guard(w http.ResponseWriter, r *http.Request) bool {
	if s.faults.ShouldFail(r.Method, r.URL.Path) {
		writeError(w, http.StatusServiceUnavailable, "TEMPORARILY_UNAVAILABLE",
			"mock server injected transient failure", true)
		return false
	}
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "at": time.Now().UTC().Format(time.RFC3339)})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string, retryable bool) {
	writeJSON(w, status, ErrorResponse{
		Error:  message,
		Code:   code,
		Status: http.StatusText(status),
		Retry:  retryable,
		At:     time.Now().UTC().Format(time.RFC3339),
	})
}

func decode(r *http.Request, target any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(target)
}

// mapDomainError 把领域错误映射为明确的 HTTP 状态码与错误码。
func mapDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, remediation.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), false)
	case errors.Is(err, remediation.ErrConflict):
		writeError(w, http.StatusConflict, "VERSION_CONFLICT", err.Error(), false)
	case errors.Is(err, remediation.ErrPlanClosed):
		writeError(w, http.StatusConflict, "PLAN_CLOSED", err.Error(), false)
	case errors.Is(err, remediation.ErrReviewFailed):
		writeError(w, http.StatusUnprocessableEntity, "REVIEW_FAILED", err.Error(), false)
	case errors.Is(err, remediation.ErrCloseBlocked):
		writeError(w, http.StatusConflict, "CLOSE_BLOCKED", err.Error(), false)
	case errors.Is(err, remediation.ErrValidation):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error(), false)
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), false)
	}
}
