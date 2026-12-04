package web

import (
	"encoding/json"
	"net/http"

	"offline-reader/internal/responsesvc"
)

type armRequest struct {
	Rules []responsesvc.Rule `json:"rules"`
}

type addRuleRequest struct {
	Rule responsesvc.Rule `json:"rule"`
}

type configRequest struct {
	LateDelayMS *int `json:"lateDelayMs"`
}

type demoMismatchRequest struct {
	Page    string `json:"page"`
	DelayMS int    `json:"delayMs"`
	Reason  string `json:"reason"`
	Status  int    `json:"status"`
}

func (s *Server) handleFaultGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Service.Config())
}

func (s *Server) handleFaultArm(w http.ResponseWriter, r *http.Request) {
	var req armRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", "请求体必须是 {\"rules\":[...]}: "+err.Error())
		return
	}
	if len(req.Rules) == 0 {
		writeJSONError(w, http.StatusBadRequest, "empty_script", "至少需要一条规则")
		return
	}
	for i := range req.Rules {
		if req.Rules[i].Target == "" {
			writeJSONError(w, http.StatusBadRequest, "bad_rule", "第 "+itoa(i+1)+" 条规则缺少 target")
			return
		}
	}
	s.Service.Arm(req.Rules)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": s.Service.Config()})
}

func (s *Server) handleFaultAdd(w http.ResponseWriter, r *http.Request) {
	var req addRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Rule.Target == "" {
		writeJSONError(w, http.StatusBadRequest, "bad_rule", "rule.target 必填")
		return
	}
	s.Service.AddRule(req.Rule)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": s.Service.Config()})
}

func (s *Server) handleFaultReset(w http.ResponseWriter, r *http.Request) {
	s.Service.Reset()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": s.Service.Config()})
}

func (s *Server) handleFaultReplay(w http.ResponseWriter, r *http.Request) {
	n := s.Service.Replay()
	if n == 0 {
		writeJSONError(w, http.StatusConflict, "no_script", "没有可重放的脚本（先 arm 或 add 规则）")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "replayedSteps": n, "config": s.Service.Config()})
}

func (s *Server) handleFaultConfig(w http.ResponseWriter, r *http.Request) {
	var req configRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.LateDelayMS != nil {
		s.Service.SetLateDelay(*req.LateDelayMS)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": s.Service.Config()})
}

// handleDemoLateMismatch arms a one-shot late:<page> failure verdict that
// disagrees with the always-available local mapping result.
func (s *Server) handleDemoLateMismatch(w http.ResponseWriter, r *http.Request) {
	var req demoMismatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Page == "" {
		req.Page = "late"
	}
	if _, ok := s.Pack.Page(req.Page); !ok {
		writeJSONError(w, http.StatusNotFound, "unknown_page", "未知页面: "+req.Page)
		return
	}
	if req.DelayMS <= 0 {
		req.DelayMS = 1200
	}
	if req.Status == 0 {
		req.Status = 503
	}
	reason := req.Reason
	if reason == "" {
		reason = "响应服务复核失败：返回注入的 " + itoa(req.Status) + " 失败响应，" +
			"结论为不可用（与本地映射的“可用”不一致）"
	}
	s.Service.Arm([]responsesvc.Rule{{
		Target:  "late:" + req.Page,
		Status:  req.Status,
		Reason:  reason,
		Times:   1,
		DelayMS: req.DelayMS,
		ID:      "demo-late-mismatch",
	}})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "armed": "late:" + req.Page, "delayMs": req.DelayMS,
		"hint":   "现在请求 GET /__api/reading/late?page=" + req.Page + " 将收到迟到的不一致结果",
		"config": s.Service.Config(),
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
