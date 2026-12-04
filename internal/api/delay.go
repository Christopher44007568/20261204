package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"
)

const requestIDHeader = "X-Request-Id"

// DelayMiddleware 为所有 API 响应注入可配置的延迟，方便前端在慢响应下
// 验证“处理中断保留前一版本”等行为，并通过响应头完成前后端对账。
//
// 延迟来源（按优先级）：
//  1. 请求头 X-Delay-Ms（便于测试按请求覆盖）
//  2. 服务启动时配置的默认延迟
//
// 响应头：
//   - X-Request-Id：透传客户端请求 ID，或由服务端生成
//   - X-Server-Delay-Ms：实际延迟毫秒数
func DelayMiddleware(defaultDelay time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			delay := defaultDelay
			if raw := r.Header.Get("X-Delay-Ms"); raw != "" {
				if ms, err := strconv.Atoi(raw); err == nil && ms >= 0 && ms <= 30000 {
					delay = time.Duration(ms) * time.Millisecond
				}
			}
			reqID := r.Header.Get(requestIDHeader)
			if reqID == "" {
				var b [8]byte
				if _, err := rand.Read(b[:]); err == nil {
					reqID = "req-" + hex.EncodeToString(b[:])
				} else {
					reqID = "req-" + strconv.FormatInt(time.Now().UnixNano(), 10)
				}
			}
			w.Header().Set(requestIDHeader, reqID)
			w.Header().Set("X-Server-Delay-Ms", strconv.FormatInt(delay.Milliseconds(), 10))
			if delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-r.Context().Done():
					return
				case <-timer.C:
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
