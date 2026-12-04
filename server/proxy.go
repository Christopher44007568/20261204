// Package main 中的 proxy.go 实现跳转策略验证的本地联调请求代理。
// 代理把请求转发给同进程内的“跳转接口”上游，并可把接口切换为
// success（302 跳转）、timeout（超过代理截止时间）、offline（连接被关闭）；
// 每次结果都写入记录器，回放时返回完全相同的核心结果（同一 recordId 与哈希）。
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	modeSuccess = "success"
	modeTimeout = "timeout"
	modeOffline = "offline"
)

const rfc3339Milli = "2006-01-02T15:04:05.000Z07:00"

// ProxyResult 是代理返回给验证器前端的统一结果信封，也是可回放的记录。
type ProxyResult struct {
	RecordID   string `json:"recordId"`
	Mode       string `json:"mode"`
	Outcome    string `json:"outcome"` // success | timeout | offline
	Status     int    `json:"status"`
	Location   string `json:"location,omitempty"`
	Body       string `json:"body,omitempty"`
	Error      string `json:"error,omitempty"`
	ElapsedMS  int64  `json:"elapsedMs"`
	At         string `json:"at"`
	Hash       string `json:"hash"`
	Replayed   bool   `json:"replayed,omitempty"`
	ReplayedAt string `json:"replayedAt,omitempty"`
}

// coreResult 是参与哈希与回放一致性比较的字段。
type coreResult struct {
	Mode     string `json:"mode"`
	Outcome  string `json:"outcome"`
	Status   int    `json:"status"`
	Location string `json:"location,omitempty"`
	Body     string `json:"body,omitempty"`
	Error    string `json:"error,omitempty"`
}

func resultHash(c coreResult) string {
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

// Recorder 保存代理结果，支持按 id 回放与列表查询。
type Recorder struct {
	mu      sync.Mutex
	seq     int
	records map[string]*ProxyResult
	order   []string
}

func NewRecorder() *Recorder {
	return &Recorder{records: map[string]*ProxyResult{}}
}

// Save 计算哈希并固化记录，返回带 recordId 的副本。
func (r *Recorder) Save(res *ProxyResult) *ProxyResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	core := coreResult{Mode: res.Mode, Outcome: res.Outcome, Status: res.Status, Location: res.Location, Body: res.Body, Error: res.Error}
	res.Hash = resultHash(core)
	res.RecordID = fmt.Sprintf("rec-%03d-%s", r.seq, res.Hash)
	stored := *res
	r.records[res.RecordID] = &stored
	r.order = append(r.order, res.RecordID)
	out := stored
	return &out
}

func (r *Recorder) Get(id string) (*ProxyResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[id]
	if !ok {
		return nil, false
	}
	cp := *rec
	return &cp, true
}

// List 返回最新在前的记录摘要。
func (r *Recorder) List() []*ProxyResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*ProxyResult, 0, len(r.order))
	for i := len(r.order) - 1; i >= 0; i-- {
		rec := r.records[r.order[i]]
		cp := *rec
		out = append(out, &cp)
	}
	return out
}

// ProxyHandler 是 Go 请求代理：转发到 upstreamBase 指向的跳转接口。
type ProxyHandler struct {
	UpstreamBase string
	Client       *http.Client
	Timeout      time.Duration
	Recorder     *Recorder
}

func NewProxyHandler(upstreamBase string, rec *Recorder) *ProxyHandler {
	return &ProxyHandler{
		UpstreamBase: strings.TrimRight(upstreamBase, "/"),
		Client: &http.Client{
			// 跳转接口的 302 必须原样返回给验证器，不自动跟随。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		Timeout:  900 * time.Millisecond,
		Recorder: rec,
	}
}

type proxyRequest struct {
	Mode     string `json:"mode"`
	Location string `json:"location"`
}

// HandleRequest POST /api/proxy/request
func (h *ProxyHandler) HandleRequest(w http.ResponseWriter, r *http.Request) {
	var req proxyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "请求体需要 JSON: {mode, location}"})
		return
	}
	mode := req.Mode
	if mode != modeSuccess && mode != modeTimeout && mode != modeOffline {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "mode 必须是 success | timeout | offline"})
		return
	}
	location := req.Location
	if strings.TrimSpace(location) == "" {
		location = "https://admin.example.com/admin/proxy-return"
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), h.Timeout)
	defer cancel()

	upstreamURL := h.UpstreamBase + "?mode=" + url.QueryEscape(mode) + "&location=" + url.QueryEscape(location)
	upReq, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError{Error: err.Error()})
		return
	}

	result := &ProxyResult{Mode: mode, At: time.Now().UTC().Format(rfc3339Milli)}
	resp, doErr := h.Client.Do(upReq)
	if doErr != nil {
		result.ElapsedMS = time.Since(start).Milliseconds()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || strings.Contains(doErr.Error(), "deadline") || strings.Contains(doErr.Error(), "timeout") {
			result.Outcome = modeTimeout
			result.Status = http.StatusGatewayTimeout
			result.Error = "接口超时：在 " + h.Timeout.String() + " 内未响应（mode=timeout）"
		} else {
			result.Outcome = modeOffline
			result.Status = http.StatusBadGateway
			result.Error = "接口离线：无法建立连接（mode=offline）：" + doErr.Error()
		}
		saved := h.Recorder.Save(result)
		writeJSON(w, result.Status, saved)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	result.ElapsedMS = time.Since(start).Milliseconds()
	result.Status = resp.StatusCode
	result.Body = string(body)
	result.Location = resp.Header.Get("Location")
	if resp.StatusCode >= 500 {
		result.Outcome = modeOffline
		result.Error = "上游返回 " + resp.Status
	} else {
		result.Outcome = modeSuccess
	}
	saved := h.Recorder.Save(result)
	writeJSON(w, http.StatusOK, saved)
}

// HandleReplay POST /api/proxy/replay {"recordId":"rec-..."}
// 回放固化记录：核心结果（含哈希）与首次完全一致，仅追加回放标记。
func (h *ProxyHandler) HandleReplay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RecordID string `json:"recordId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.RecordID == "" {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "需要 {recordId}"})
		return
	}
	rec, ok := h.Recorder.Get(body.RecordID)
	if !ok {
		writeJSON(w, http.StatusNotFound, apiError{Error: "记录不存在：" + body.RecordID})
		return
	}
	rec.Replayed = true
	rec.ReplayedAt = time.Now().UTC().Format(rfc3339Milli)
	writeJSON(w, http.StatusOK, rec)
}

// HandleRecords GET /api/proxy/records
func (h *ProxyHandler) HandleRecords(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"records": h.Recorder.List()})
}

// HandleUpstream 是代理背后的“跳转接口”：按 mode 切换成功 302 / 延迟超时 / 直接断连。
func HandleUpstream(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	location := r.URL.Query().Get("location")
	if strings.TrimSpace(location) == "" {
		location = "https://redirect.example.com/landing"
	}
	switch mode {
	case modeSuccess:
		w.Header().Set("Location", location)
		w.Header().Set("X-Upstream-Mode", modeSuccess)
		w.WriteHeader(http.StatusFound)
		_, _ = w.Write([]byte(`{"upstream":"redirect-interface","mode":"success"}`))
	case modeTimeout:
		// 超过代理侧截止时间；代理会先返回 504，这里的等待在连接取消后结束。
		time.Sleep(2500 * time.Millisecond)
		w.Header().Set("X-Upstream-Mode", modeTimeout)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"upstream":"redirect-interface","mode":"timeout"}`))
	case modeOffline:
		// 直接劫持连接并关闭，模拟接口离线（客户端收到连接中断）。
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				_ = conn.Close()
				return
			}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"offline"}`))
	default:
		writeJSON(w, http.StatusBadRequest, apiError{Error: "unknown upstream mode"})
	}
}
