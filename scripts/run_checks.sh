#!/usr/bin/env bash
# 复现任务要求的全部跑测与第二件判定标准（乱序补传 + 八路并发一致性）。
set -euo pipefail

cd "$(dirname "$0")/.."

echo "########## go build ./... ##########"
go build ./...

echo "########## go vet ./... ##########"
go vet ./...

echo "########## gofmt -l . ##########"
unformatted="$(gofmt -l .)"
if [ -n "${unformatted}" ]; then
  echo "unformatted files:"
  echo "${unformatted}"
  exit 1
fi
echo "gofmt clean"

echo "########## go test ./... -count=1 ##########"
go test ./... -count=1

echo "########## go test ./... -count=1 -v ##########"
go test ./... -count=1 -v

echo "########## go test ./... -count=3 -race ##########"
go test ./... -count=3 -race

echo "########## scenario verification (shuffled backfill x2 + 8-way concurrency) ##########"
go run ./cmd/verify-scenario

echo "ALL CHECKS PASSED"
