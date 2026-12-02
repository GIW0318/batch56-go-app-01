#!/usr/bin/env bash
# batch56-go-app-catalog-09 交付核对脚本：
# 格式化/构建/静态检查 -> 既有测试（原样）-> 证据链与并发核对工具（普通 + race）。
# 用法: bash scripts/verify.sh
set -euo pipefail

cd "$(dirname "$0")/.."
mkdir -p artifacts/verification
LOG="artifacts/verification/verify-all.log"

{
  echo "=============================================================="
  echo "verify run at $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "go: $(go version)"
  echo "=============================================================="

  echo "## gofmt -l . (empty = formatted)"
  gofmt -l .

  echo "## go build ./..."
  go build ./...
  echo "build OK"

  echo "## go vet ./..."
  go vet ./...
  echo "vet OK"

  echo "## go test ./... -count=1 -v"
  go test ./... -count=1 -v

  echo "## go test -race ./... -count=1"
  go test -race ./... -count=1

  echo "## evidence-chain + concurrency harness (normal)"
  go run ./cmd/evidencechain

  echo "## evidence-chain + concurrency harness (-race)"
  go run -race ./cmd/evidencechain

  echo "=============================================================="
  echo "ALL VERIFICATION STEPS PASSED"
  echo "=============================================================="
} 2>&1 | tee "$LOG"
