#!/usr/bin/env bash
# Full acceptance gate for batch56-go-app-audit-01 / AuditChainSplicer.
# Runs build, vet, the immutable 15-case suite and the acceptance demo,
# saving logs under artifacts/.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
mkdir -p artifacts

echo "== go build ./..."
go build ./...

echo "== go vet ./..."
go vet ./...

echo "== go test ./... -count=1 -v"
go test ./... -count=1 -v 2>&1 | tee artifacts/go-test-15.log

echo "== go run ./cmd/acceptance"
go run ./cmd/acceptance 2>&1 | tee artifacts/acceptance-report.txt

echo "All acceptance steps completed. Logs: artifacts/go-test-15.log, artifacts/acceptance-report.txt"
