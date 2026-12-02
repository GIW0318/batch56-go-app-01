#!/usr/bin/env bash
# Reproduce the acceptance run (`go test ./...`) plus the real rotation and
# retirement end-to-end review. Output is captured under records/.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
mkdir -p records

{
  echo "### captured at (UTC): $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "### host: $(uname -a)"
  echo "### go: $(go version)"
  echo
  echo "===== gofmt -l . (no files listed means formatted) ====="
  gofmt -l .
  echo "(gofmt check done)"
  echo
  echo "===== go vet ./... ====="
  go vet ./...
  echo "go vet OK"
  echo
  echo "===== go build ./... ====="
  go build ./...
  echo "go build OK"
  echo
  echo "===== go test ./... -v -count=1 ====="
  go test ./... -v -count=1
} 2>&1 | tee records/go-test-record.txt

{
  echo "### captured at (UTC): $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "### real rotation (1->2) and retirement (1) review"
  echo "### command: go run ./verify/e2e"
  echo
  go run ./verify/e2e
} 2>&1 | tee records/e2e-rotation-retirement-record.txt

echo
echo "Records written:"
echo "  $ROOT/records/go-test-record.txt"
echo "  $ROOT/records/e2e-rotation-retirement-record.txt"
