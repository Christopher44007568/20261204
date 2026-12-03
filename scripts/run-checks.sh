#!/usr/bin/env bash
# 全量本地验收：Go 单测/竞态检查 + Node 状态机测试 + API E2E + 并发页面比较 + Playwright UI E2E。
set -euo pipefail
cd "$(dirname "$0")/.."

API_PORT="${API_PORT:-18035}"
UI_PORT="${UI_PORT:-18036}"
BIN="/tmp/pubintake-checks-bin-$$"
PIDS=()

cleanup() {
  for pid in "${PIDS[@]:-}"; do kill "$pid" 2>/dev/null || true; done
  wait 2>/dev/null || true
  rm -f "$BIN"
}
trap cleanup EXIT

echo "== 1/5 Go 格式化 / vet / 单测 =="
gofmt -w main.go internal
go vet ./...
go test ./...

echo "== 2/5 Node 状态机测试 =="
npm test

echo "== 3/5 构建 =="
go build -o "$BIN" .

start_server() {
  local port="$1" data_dir="$2"
  DATA_DIR="$data_dir" PORT="$port" HOST="127.0.0.1" "$BIN" >"$data_dir/server.log" 2>&1 &
  PIDS+=("$!")
  for _ in $(seq 1 60); do
    if curl -sf "http://127.0.0.1:${port}/api/health" >/dev/null 2>&1; then return 0; fi
    sleep 0.25
  done
  echo "server on $port did not become healthy; log:" >&2
  cat "$data_dir/server.log" >&2 || true
  return 1
}

API_DATA="$(mktemp -d /tmp/pubintake-checks-api-XXXXXX)"
UI_DATA="$(mktemp -d /tmp/pubintake-checks-ui-XXXXXX)"

echo "== 4/5 API E2E + 并发页面比较 (port ${API_PORT}) =="
start_server "$API_PORT" "$API_DATA"
BASE_URL="http://127.0.0.1:${API_PORT}" node scripts/page-compare.mjs
BASE_URL="http://127.0.0.1:${API_PORT}" node scripts/e2e-api.mjs

echo "== 5/5 Playwright UI E2E (fresh seed, port ${UI_PORT}) =="
start_server "$UI_PORT" "$UI_DATA"
BASE_URL="http://127.0.0.1:${UI_PORT}" node scripts/ui-e2e.mjs

echo ""
echo "ALL CHECKS PASSED"
echo "截图: artifacts/screenshots/  并发比较输出: artifacts/compare/"
