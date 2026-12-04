#!/usr/bin/env bash
# Build the Go reader and run the Playwright end-to-end scenario suite.
# Uses the Playwright + Chromium already installed under /home/hj/pwtest
# when available; override with PLAYWRIGHT_MODULE / CHROME_BIN.
set -euo pipefail
cd "$(dirname "$0")/.."

echo "==> go build"
go build -o /tmp/reader-e2e-server .

echo "==> node scripts/e2e-check.cjs"
node scripts/e2e-check.cjs
