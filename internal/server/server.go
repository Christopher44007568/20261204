package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"html2mdsafe/internal/html2md"
)

const maxBodyBytes = 4 << 20 // 4 MiB

// Server 组合转换接口桩与静态页面。
type Server struct {
	jobs   *JobStore
	static http.Handler
}

func New(staticHandler http.Handler) *Server {
	return &Server{jobs: newJobStore(), static: staticHandler}
}

// Handler 构造路由：Go 接口桩为安全转换提供稳定可预期的 JSON 结构，
// 页面只通过这些接口获取结果，转换调用本身不触碰页面选择状态。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/samples", s.handleSamples)
	mux.HandleFunc("POST /api/convert", s.handleConvertSync)
	mux.HandleFunc("POST /api/convert/jobs", s.handleCreateJob)
	mux.HandleFunc("GET /api/convert/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/convert/jobs/{id}/cancel", s.handleCancelJob)
	mux.Handle("/", s.static)
	return withCommonHeaders(logRequests(mux))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": code, "message": message})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"engine":  html2md.EngineID,
		"service": "html2md-safe-converter",
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

type convertRequest struct {
	HTML    string `json:"html"`
	DelayMs int    `json:"delayMs"`
}

func decodeConvertRequest(w http.ResponseWriter, r *http.Request) (string, int, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req convertRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON："+err.Error())
		return "", 0, false
	}
	if strings.TrimSpace(req.HTML) == "" {
		writeError(w, http.StatusBadRequest, "html_required", "缺少 html 字段或内容为空")
		return "", 0, false
	}
	return req.HTML, req.DelayMs, true
}

// handleConvertSync 同步转换：直接返回完整可预期结构（含 markdown 与丢弃原因）。
func (s *Server) handleConvertSync(w http.ResponseWriter, r *http.Request) {
	html, _, ok := decodeConvertRequest(w, r)
	if !ok {
		return
	}
	result := html2md.Convert(html)
	writeJSON(w, http.StatusOK, result)
}

// ---------- 可取消的异步作业（接口桩模拟处理延迟） ----------

type JobStatus string

const (
	StatusQueued   JobStatus = "queued"
	StatusRunning  JobStatus = "running"
	StatusDone     JobStatus = "done"
	StatusCanceled JobStatus = "canceled"
	StatusError    JobStatus = "error"
)

type Job struct {
	id        string
	mu        sync.Mutex
	status    JobStatus
	result    *html2md.Result
	errMsg    string
	created   time.Time
	updated   time.Time
	cancelCtx context.CancelFunc
	done      chan struct{}
}

func (j *Job) snapshot() jobSnapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	snap := jobSnapshot{
		JobID:     j.id,
		Status:    string(j.status),
		Result:    j.result,
		Error:     j.errMsg,
		CreatedAt: j.created.UTC().Format(time.RFC3339Nano),
		UpdatedAt: j.updated.UTC().Format(time.RFC3339Nano),
	}
	return snap
}

func (j *Job) setStatus(status JobStatus) {
	j.mu.Lock()
	j.status = status
	j.updated = time.Now()
	j.mu.Unlock()
}

func (j *Job) complete(result html2md.Result) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status == StatusCanceled {
		return
	}
	j.result = &result
	j.status = StatusDone
	j.updated = time.Now()
}

func (j *Job) fail(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status == StatusCanceled {
		return
	}
	j.errMsg = err.Error()
	j.status = StatusError
	j.updated = time.Now()
}

type jobSnapshot struct {
	JobID     string          `json:"jobId"`
	Status    string          `json:"status"`
	Result    *html2md.Result `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	CreatedAt string          `json:"createdAt"`
	UpdatedAt string          `json:"updatedAt"`
}

type JobStore struct {
	mu   sync.Mutex
	jobs map[string]*Job
}

func newJobStore() *JobStore {
	return &JobStore{jobs: map[string]*Job{}}
}

func (st *JobStore) put(j *Job) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.jobs[j.id] = j
	// 简单保留最近 128 个作业，避免内存无限增长。
	if len(st.jobs) > 128 {
		for id, old := range st.jobs {
			if old.snapshot().Status == string(StatusDone) || old.snapshot().Status == string(StatusCanceled) || old.snapshot().Status == string(StatusError) {
				delete(st.jobs, id)
				if len(st.jobs) <= 128 {
					break
				}
			}
		}
	}
}

func (st *JobStore) get(id string) *Job {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.jobs[id]
}

func newJobID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "job_" + hex.EncodeToString(b)
}

func clampDelay(ms int) time.Duration {
	if ms < 0 {
		ms = 0
	}
	if ms > 2000 {
		ms = 2000
	}
	if ms == 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	html, delayMs, ok := decodeConvertRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	job := &Job{
		id:        newJobID(),
		status:    StatusQueued,
		created:   now,
		updated:   now,
		cancelCtx: cancel,
		done:      make(chan struct{}),
	}
	s.jobs.put(job)

	delay := clampDelay(delayMs)
	go func() {
		defer close(job.done)
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				job.setStatus(StatusCanceled)
				return
			}
		}
		if ctx.Err() != nil {
			job.setStatus(StatusCanceled)
			return
		}
		job.setStatus(StatusRunning)
		defer func() {
			if rec := recover(); rec != nil {
				job.fail(fmt.Errorf("转换内部错误: %v", rec))
			}
		}()
		result := html2md.Convert(html)
		if ctx.Err() != nil {
			job.setStatus(StatusCanceled)
			return
		}
		job.complete(result)
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"jobId":     job.id,
		"status":    string(StatusQueued),
		"pollUrl":   "/api/convert/jobs/" + job.id,
		"cancelUrl": "/api/convert/jobs/" + job.id + "/cancel",
	})
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job := s.jobs.get(id)
	if job == nil {
		writeError(w, http.StatusNotFound, "job_not_found", "作业不存在或已被清理: "+id)
		return
	}
	writeJSON(w, http.StatusOK, job.snapshot())
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job := s.jobs.get(id)
	if job == nil {
		writeError(w, http.StatusNotFound, "job_not_found", "作业不存在或已被清理: "+id)
		return
	}
	job.cancelCtx()
	snap := job.snapshot()
	if snap.Status == string(StatusQueued) || snap.Status == string(StatusRunning) {
		job.setStatus(StatusCanceled)
		snap = job.snapshot()
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobId": id, "status": snap.Status})
}

// ---------- 通用中间件 ----------

func withCommonHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (rec *statusRecorder) WriteHeader(code int) {
	rec.status = code
	rec.ResponseWriter.WriteHeader(code)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	})
}
