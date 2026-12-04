// Command offline-reader runs the offline HTML content-package reader:
// a trusted host UI, a mapping gateway for the local content pack, and a
// scriptable Go response service that emits repeatable failure responses.
package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"offline-reader/internal/pack"
	"offline-reader/internal/responsesvc"
	"offline-reader/internal/web"
)

//go:embed web
var webFS embed.FS

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func main() {
	addr := flag.String("addr", envOr("READER_ADDR", "127.0.0.1:18106"), "HTTP 监听地址")
	packDir := flag.String("pack", envOr("READER_PACK", "./pack"), "本地内容包目录（含 pack.json）")
	lateDelay := flag.Int("late-delay", envInt("READER_LATE_DELAY_MS", 450), "健康迟到结果的默认延迟毫秒")
	faultTarget := flag.String("fault-target", envOr("READER_FAULT_TARGET", ""), "启动即武装的故障目标，如 page:quickstart")
	faultStatus := flag.Int("fault-status", envInt("READER_FAULT_STATUS", 503), "启动故障状态码")
	faultTimes := flag.Int("fault-times", envInt("READER_FAULT_TIMES", 0), "启动故障触发次数（0=无限）")
	faultDelay := flag.Int("fault-delay", envInt("READER_FAULT_DELAY_MS", 0), "启动故障延迟毫秒")
	flag.Parse()

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	p, err := pack.Load(resolvePackDir(*packDir))
	if err != nil {
		log.Fatalf("加载内容包失败: %v", err)
	}

	svc := responsesvc.New()
	svc.SetLateDelay(*lateDelay)
	if *faultTarget != "" {
		svc.Arm([]responsesvc.Rule{{
			Target: *faultTarget, Status: *faultStatus, Times: *faultTimes, DelayMS: *faultDelay,
			Reason: fmt.Sprintf("启动参数注入失败：%s -> %d（times=%d）", *faultTarget, *faultStatus, *faultTimes),
			ID:     "startup-seed",
		}})
		log.Printf("已武装启动故障规则 %s -> %d", *faultTarget, *faultStatus)
	}

	hostFS, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("宿主资源嵌入失败: %v", err)
	}

	server := web.New(p, svc, hostFS)
	if err := server.ListenAndServe(*addr); err != nil && !strings.Contains(err.Error(), "Server closed") {
		log.Fatalf("服务退出: %v", err)
	}
}

// resolvePackDir accepts the requested pack directory and, if it has no
// pack.json, walks upward looking for a sibling pack/ directory so the
// server also starts when launched from a subdirectory.
func resolvePackDir(requested string) string {
	if _, err := os.Stat(filepath.Join(requested, "pack.json")); err == nil {
		return requested
	}
	abs, err := filepath.Abs(requested)
	if err != nil {
		return requested
	}
	dir := abs
	for i := 0; i < 6; i++ {
		candidate := filepath.Join(dir, "pack")
		if _, err := os.Stat(filepath.Join(candidate, "pack.json")); err == nil {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return requested
}
