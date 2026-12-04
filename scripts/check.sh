#!/usr/bin/env bash
# Run all offline checks: Go formatting/vet/tests and Node host-core tests.
# The Playwright E2E suite is separate: bash scripts/run-e2e.sh
set -euo pipefail
cd "$(dirname "$0")/.."

echo "==> gofmt"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  echo "gofmt needs formatting:"
  echo "$unformatted"
  exit 1
fi

echo "==> go vet"
go vet ./...

echo "==> go test -race"
go test -race -count=1 ./...

echo "==> node --test host-core"
node --test 'web/tests/*.test.mjs'

echo "ALL CHECKS PASSED"
