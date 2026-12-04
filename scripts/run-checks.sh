#!/usr/bin/env bash
# 全量本地验收：JS 语法、Node 单测、Go 格式化/vet/单测（含竞态）、
# API 端到端契约、Playwright UI 端到端。e2e 脚本会自行构建并启动 Go 服务。
set -euo pipefail
cd "$(dirname "$0")/.."

echo "== 1/5 JS 语法检查 =="
npm run check:js

echo "== 2/5 Node 单元测试（预览渲染/结构分析） =="
npm test

echo "== 3/5 Go 格式化 / vet / 单元测试（-race） =="
gofmt -w main.go internal
go vet ./...
go test ./... -count=1 -race

echo "== 4/5 API 端到端验收（37 项契约/取消/幂等） =="
node scripts/e2e-api.mjs

echo "== 5/5 Playwright UI 端到端验收（34 项页面行为） =="
node scripts/ui-e2e.mjs

echo ""
echo "ALL CHECKS PASSED"
echo "报告: artifacts/e2e-api-summary.json / artifacts/ui-e2e-summary.json"
echo "截图: artifacts/screenshots/ui-success.png / ui-cancel-restored.png"
