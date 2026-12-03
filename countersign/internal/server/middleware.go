package server

import (
	"net/http"
	"time"

	"countersign/internal/store"
)

// timeoutHold 是超时模式下服务端挂起请求的时长；
// 前端的请求超时更短，会先中断并允许用户本地重试。
const timeoutHold = 5 * time.Second

// modeMiddleware 让接口在离线 / 超时 / 成功三种链路间切换，便于本地测试。
// 模式控制接口自身不受影响，保证测试时随时可以切回成功。
func (s *Server) modeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/mode" {
			next.ServeHTTP(w, r)
			return
		}
		switch s.store.Mode() {
		case store.ModeOffline:
			writeError(w, http.StatusServiceUnavailable, "offline",
				"后端已切换到离线模式，可在恢复后重试")
			return
		case store.ModeTimeout:
			select {
			case <-time.After(timeoutHold):
			case <-r.Context().Done():
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// idempotencyMiddleware 对带 Idempotency-Key 的写请求做去重：
// 同键重复投递（例如回到前台后重试）直接返回首次结果，只保留一份副作用。
func (s *Server) idempotencyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" || r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		if rec, ok := s.store.LookupIdempotency(key); ok {
			w.Header().Set("Idempotent-Replayed", "true")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(rec.Status)
			_, _ = w.Write(rec.Body)
			return
		}

		rec := &recordingWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		// 仅缓存成功处理的响应；失败请求允许带同一键修正后重试。
		if rec.status >= 200 && rec.status < 300 {
			s.store.SaveIdempotency(key, rec.status, rec.body)
		}
	})
}
