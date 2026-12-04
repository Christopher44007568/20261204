package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"embedpolicy/internal/policy"
)

// cachedResponse 是同一 actionId 首次成功响应的幂等缓存。
type cachedResponse struct {
	status int
	body   []byte
}

// Simulator 是“编辑内容嵌入策略操作”的本地 Go 数据模拟器：
// 它不持有任何文档/权限共享状态，每次请求都依据请求体中的文档快照
// 与操作计算结果；延迟与故障注入也只由当前请求携带。
// 唯一的跨请求记录是 actionId 幂等缓存，用于让重试返回同一副作用，
// 缓存有界且只影响同一逻辑动作的重试。
type Simulator struct {
	mu       sync.Mutex
	cache    map[string]*cachedResponse
	order    []string
	seq      int
	maxCache int
	now      func() time.Time
	sleep    func(time.Duration)
}

// NewSimulator 构造模拟器。
func NewSimulator() *Simulator {
	return &Simulator{
		cache:    map[string]*cachedResponse{},
		maxCache: 128,
		now:      time.Now,
		sleep:    time.Sleep,
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// handleHealth 用于本地联调探活。
func (s *Simulator) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"service":  "embed-policy-go-simulator",
		"scope":    "request-scoped",
		"serverTs": s.now().UnixMilli(),
	})
}

// handleBootstrap 返回权威种子文档、全量分析、权限目录与导入样例。
func (s *Simulator) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	doc := policy.SeedDocument()
	rep := policy.AnalyzeDocument(doc)
	writeJSON(w, http.StatusOK, map[string]any{
		"document":       doc,
		"report":         rep,
		"catalog":        policy.Catalog(),
		"importSample":   policy.SampleImportDocument(),
		"defaultDelayMs": 650,
		"simulator":      "go-data-simulator",
	})
}

// handleOperation 处理统一的策略操作请求。
func (s *Simulator) handleOperation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
			"ok": false, "error": map[string]string{"code": "METHOD_NOT_ALLOWED", "message": "仅支持 POST"},
		})
		return
	}
	var req policy.OperationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "error": map[string]string{"code": "BAD_JSON", "message": "请求体不是合法 JSON：" + err.Error()},
		})
		return
	}

	delay := simulatedDelay(req.DelayMs)

	// 请求级故障注入：只影响当前请求，服务器不保存全局故障模式。
	if req.Sim != nil && strings.EqualFold(strings.TrimSpace(req.Sim.Mode), "fail") {
		s.sleep(delay)
		status := req.Sim.Status
		if status < http.StatusBadRequest || status > 599 {
			status = http.StatusInternalServerError
		}
		msg := strings.TrimSpace(req.Sim.Message)
		if msg == "" {
			msg = "Go 数据模拟器按当前请求注入的失败（仅作用于本次请求，重试可恢复）"
		}
		writeJSON(w, status, map[string]any{
			"ok":       false,
			"actionId": req.ActionID,
			"error":    map[string]string{"code": "SIMULATED_FAILURE", "message": msg},
		})
		return
	}

	// 幂等重放：同一 actionId 的重试直接返回首次成功响应，
	// 保留同一 effectId / seq，不产生新的模拟副作用。
	if cached := s.cached(req.ActionID); cached != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(cached.status)
		var resp policy.OperationResponse
		if err := json.Unmarshal(cached.body, &resp); err == nil {
			resp.Replayed = true
			out, _ := json.Marshal(resp)
			_, _ = w.Write(out)
			return
		}
		_, _ = w.Write(cached.body)
		return
	}

	start := s.now()
	s.sleep(delay)
	resp, err := policy.Process(req)
	if err != nil {
		if oe, ok := err.(*policy.OperationError); ok {
			writeJSON(w, oe.HTTPStatus, map[string]any{
				"ok": false, "actionId": req.ActionID,
				"error": map[string]string{"code": oe.Code, "message": oe.Message},
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"ok": false, "error": map[string]string{"code": "INTERNAL", "message": err.Error()},
		})
		return
	}

	resp.ServerTS = s.now().UnixMilli()
	resp.LatencyMs = s.now().Sub(start).Milliseconds()
	s.mu.Lock()
	s.seq++
	resp.Effect = &policy.EffectRecord{
		EffectID:  fmt.Sprintf("eff-%04d", s.seq),
		Seq:       s.seq,
		ActionID:  req.ActionID,
		Changes:   resp.Changes,
		CreatedAt: s.now().UnixMilli(),
	}
	body, _ := json.Marshal(resp)
	s.storeCached(req.ActionID, &cachedResponse{status: http.StatusOK, body: body})
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func (s *Simulator) cached(actionID string) *cachedResponse {
	if strings.TrimSpace(actionID) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache[actionID]
}

func (s *Simulator) storeCached(actionID string, c *cachedResponse) {
	if strings.TrimSpace(actionID) == "" {
		return
	}
	s.cache[actionID] = c
	s.order = append(s.order, actionID)
	for len(s.order) > s.maxCache {
		old := s.order[0]
		s.order = s.order[1:]
		delete(s.cache, old)
	}
}

// simulatedDelay 把客户端期望延迟夹紧到 [0, 4s]；未指定时给 40ms 基础延迟。
func simulatedDelay(ms int) time.Duration {
	if ms < 0 {
		ms = 0
	}
	if ms > 4000 {
		ms = 4000
	}
	if ms == 0 {
		ms = 40
	}
	return time.Duration(ms) * time.Millisecond
}
