#!/usr/bin/env bash
# batch56-go-app-audit-02 交付自查脚本：在任务包根目录执行。
# 用法：bash delivery/run-checks.sh
# 作用：格式化/构建/vet -> 15 条验收（含 -race）-> 复现程序（含 -race），
# 全部输出落盘到 delivery/ 目录。
set -u

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${SCRIPT_DIR}"
cd "${ROOT_DIR}" || exit 2

fail=0

run() {
  local name="$1"; shift
  local log="${OUT_DIR}/${name}.log"
  echo "==> ${name}: $*"
  if "$@" >"${log}" 2>&1; then
    echo "    OK  -> ${log}"
  else
    echo "    FAIL -> ${log}"
    fail=1
  fi
}

echo "task root: ${ROOT_DIR}"
go version

unformatted="$(gofmt -l .)"
if [ -z "${unformatted}" ]; then
  echo "gofmt: all files formatted"
else
  echo "gofmt needs formatting: ${unformatted}"
  fail=1
fi

run go-build        go build ./...
run go-vet          go vet ./...
run go-test-v       go test ./... -count=1 -v
run go-test-race    go test ./... -count=1 -race
run repro           go run ./repro
run repro-race      go run -race ./repro

echo
echo "---- 15 条验收结果汇总 ----"
grep -E '^--- (PASS|FAIL)' "${OUT_DIR}/go-test-v.log" | sort | uniq -c || true
echo "PASS count: $(grep -c '^--- PASS' "${OUT_DIR}/go-test-v.log" || true)"
echo "FAIL count: $(grep -c '^--- FAIL' "${OUT_DIR}/go-test-v.log" || true)"

echo
if [ "${fail}" -eq 0 ]; then
  echo "ALL CHECKS GREEN"
else
  echo "SOME CHECKS FAILED — inspect logs in ${OUT_DIR}"
fi
exit "${fail}"
