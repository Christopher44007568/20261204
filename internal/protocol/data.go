// Package protocol holds the read-only protocol fixtures served by the Go
// process: protocol message samples and historical timeout records.
//
// The Go service never participates in isolation, identity matching,
// permission or duplicate decisions. Those rules live entirely in the
// frontend protocol guard (assets/web/js/core/guard.mjs).
package protocol

// Sample is one captured protocol message that the test bench can load,
// replay or run through schema compatibility checks.
type Sample struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Direction       string         `json:"direction"` // request | response
	MessageType     string         `json:"messageType"`
	CapturedVersion string         `json:"capturedVersion"`
	Payload         map[string]any `json:"payload"`
	Note            string         `json:"note"`
}

// TimeoutRecord is a historical timeout observation. The live bench keeps
// its own timeout log; these records are the seeded Go-provided history.
type TimeoutRecord struct {
	ID          string `json:"id"`
	RequestID   string `json:"requestId"`
	MessageType string `json:"messageType"`
	SentAt      string `json:"sentAt"` // RFC3339, UTC
	TimeoutMS   int    `json:"timeoutMs"`
	Outcome     string `json:"outcome"` // always "timeout"
	Detail      string `json:"detail"`
}

// ServiceInfo describes the local data service.
type ServiceInfo struct {
	Name               string   `json:"name"`
	Version            string   `json:"version"`
	LocalOnly          bool     `json:"localOnly"`
	Role               string   `json:"role"`
	Provides           []string `json:"provides"`
	DecisionInFrontend bool     `json:"decisionInFrontend"`
}

// Info returns static service metadata.
func Info() ServiceInfo {
	return ServiceInfo{
		Name:               "ipb-bench-data",
		Version:            "1.0.0",
		LocalOnly:          true,
		Role:               "提供协议消息样例与超时记录（只读数据）",
		Provides:           []string{"protocol-samples", "timeout-records"},
		DecisionInFrontend: true,
	}
}

// Samples returns the deterministic protocol message library. One legacy
// response sample (rpc.echo-response-legacy) intentionally uses the old
// v1.0 field shape so schema upgrades surface compatibility results.
func Samples() []Sample {
	return []Sample{
		{
			ID:              "smp-ping-request",
			Name:            "ping 请求",
			Direction:       "request",
			MessageType:     "ping",
			CapturedVersion: "1.0",
			Payload:         map[string]any{"nonce": "n-20261204-01"},
			Note:            "连通性探测请求，携带随机 nonce。",
		},
		{
			ID:              "smp-ping-response",
			Name:            "ping 响应",
			Direction:       "response",
			MessageType:     "ping",
			CapturedVersion: "1.0",
			Payload:         map[string]any{"pong": true, "nonce": "n-20261204-01"},
			Note:            "原样回填 nonce 的 pong 响应。",
		},
		{
			ID:              "smp-info-request",
			Name:            "plugin.info 请求",
			Direction:       "request",
			MessageType:     "plugin.info",
			CapturedVersion: "1.0",
			Payload:         map[string]any{},
			Note:            "查询插件元数据，请求负载为空对象。",
		},
		{
			ID:              "smp-info-response",
			Name:            "plugin.info 响应",
			Direction:       "response",
			MessageType:     "plugin.info",
			CapturedVersion: "1.0",
			Payload: map[string]any{
				"name":         "bench-plugin",
				"version":      "1.0.0",
				"capabilities": []any{"ping", "plugin.info", "rpc.echo", "session.sync"},
			},
			Note: "沙箱 iframe 插件自报能力列表。",
		},
		{
			ID:              "smp-echo-request",
			Name:            "rpc.echo 请求",
			Direction:       "request",
			MessageType:     "rpc.echo",
			CapturedVersion: "1.0",
			Payload:         map[string]any{"text": "你好，插件"},
			Note:            "最常用的回显调用，需要 operator 权限。",
		},
		{
			ID:              "smp-echo-response",
			Name:            "rpc.echo 响应（现行）",
			Direction:       "response",
			MessageType:     "rpc.echo",
			CapturedVersion: "1.0",
			Payload:         map[string]any{"echo": "你好，插件", "code": 0},
			Note:            "现行响应形状：echo + code。",
		},
		{
			ID:              "smp-echo-response-legacy",
			Name:            "rpc.echo 响应（旧协议 v0.9）",
			Direction:       "response",
			MessageType:     "rpc.echo",
			CapturedVersion: "0.9",
			Payload:         map[string]any{"result": "你好，旧字段", "ok": true},
			Note:            "旧协议样例：使用 result/ok 字段，升级到严格 Schema 后应判定不兼容。",
		},
		{
			ID:              "smp-sync-request",
			Name:            "session.sync 请求",
			Direction:       "request",
			MessageType:     "session.sync",
			CapturedVersion: "1.0",
			Payload:         map[string]any{"sessionId": "sess-7f3a", "cursor": 42},
			Note:            "按会话游标同步状态。",
		},
		{
			ID:              "smp-sync-response",
			Name:            "session.sync 响应",
			Direction:       "response",
			MessageType:     "session.sync",
			CapturedVersion: "1.0",
			Payload:         map[string]any{"sessionId": "sess-7f3a", "cursor": 43, "synced": true},
			Note:            "服务端推进后的新游标。",
		},
	}
}

// TimeoutRecords returns deterministic historical timeout observations.
func TimeoutRecords() []TimeoutRecord {
	return []TimeoutRecord{
		{
			ID:          "to-rec-0001",
			RequestID:   "req-hist-0007",
			MessageType: "rpc.echo",
			SentAt:      "2026-12-04T01:12:30Z",
			TimeoutMS:   1500,
			Outcome:     "timeout",
			Detail:      "插件 iframe 挂起（hang 模式），截止时间内无任何响应。",
		},
		{
			ID:          "to-rec-0002",
			RequestID:   "req-hist-0011",
			MessageType: "plugin.info",
			SentAt:      "2026-12-04T01:18:02Z",
			TimeoutMS:   1000,
			Outcome:     "timeout",
			Detail:      "沙箱加载慢，首条 info 请求超过 1s 超时阈值。",
		},
		{
			ID:          "to-rec-0003",
			RequestID:   "req-hist-0019",
			MessageType: "session.sync",
			SentAt:      "2026-12-04T02:05:47Z",
			TimeoutMS:   2000,
			Outcome:     "timeout",
			Detail:      "重复标签页竞争导致插件未收到同步请求，超时后重发获得新请求 ID。",
		},
		{
			ID:          "to-rec-0004",
			RequestID:   "req-hist-0023",
			MessageType: "rpc.echo",
			SentAt:      "2026-12-04T02:41:19Z",
			TimeoutMS:   800,
			Outcome:     "timeout",
			Detail:      "短超时配置下的正常超时演练，迟到响应被过期请求规则拒绝。",
		},
	}
}
