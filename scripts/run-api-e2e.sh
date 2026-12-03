#!/usr/bin/env bash
# 构建并启动 Go 服务（临时数据目录），运行 API 端到端验收后自动关闭服务。
set -euo pipefail
cd "$(dirname "$0")/.."

PORT="${PORT:-18035}"
DATA_DIR="$(mktemp -d /tmp/pubintake-api-XXXXXX)"
BIN="/tmp/pubintake-api-bin-$$"

echo "[run-api-e2e] go build -> $BIN"
go build -o "$BIN" .

echo "[run-api-e2e] start server on 127.0.0.1:${PORT} data=${DATA_DIR}"
DATA_DIR="$DATA_DIR" PORT="$PORT" HOST="127.0.0.1" "$BIN" >"$DATA_DIR/server.log" 2>&1 &
PID=$!
cleanup() { kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; rm -f "$BIN"; }
trap cleanup EXIT

for _ in $(seq 1 60); do
  if curl -sf "http://127.0.0.1:${PORT}/api/health" >/dev/null 2>&1; then break; fi
  sleep 0.25
done

BASE_URL="http://127.0.0.1:${PORT}" node scripts/e2e-api.mjs
