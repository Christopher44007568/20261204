package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

// cspHitCounter 记录 /api/csp 被请求的次数，用于模拟接口延迟。
var cspHitCounter int64

// 前 slowRequests 次请求会延迟 slowDelay，超过客户端超时从而触发重试。
const (
	slowRequests = 2
	slowDelay    = 2500 * time.Millisecond
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/resources", handleResources)
	mux.HandleFunc("GET /api/csp", handleCSP)
	mux.Handle("/", http.FileServer(http.Dir("static")))

	addr := ":8461"
	log.Printf("CSP 生成器已启动: http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// handleResources 返回本地资源清单（候选来源，含合法/非法/未知条目）。
func handleResources(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile("resources.json")
	if err != nil {
		http.Error(w, "读取资源清单失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(data)
}

// handleCSP 数据模拟器：前几次请求故意延迟，迫使客户端超时重试。
func handleCSP(w http.ResponseWriter, r *http.Request) {
	hit := atomic.AddInt64(&cspHitCounter, 1)
	if hit <= slowRequests {
		log.Printf("/api/csp 第 %d 次请求：模拟延迟 %s", hit, slowDelay)
		time.Sleep(slowDelay)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"hit":       hit,
		"simulated": hit <= slowRequests,
		"server":    "cspgen-go",
	})
}
