#!/bin/bash
# test_gate.sh — 测试门禁（0.6.616 C3）
#
# 目的：把「本地跑的子集 ≠ CI 跑的」这种漂移钉住。入口固定三步、顺序固定：
#   ① go vet ./...          静态检查（含 embed 包，依赖 web/dist）
#   ② go test -shuffle=on  全量单测（-timeout 300s，TMPDIR=/tmp）
#   ③ go test -race        并发敏感四包：api / pipeline / operation / task
# 任一步非 0 立即退出非 0（set -e），后面的步骤不再跑 —— 失败原因就是第一个红。
#
# 用法：
#   bash tools/test_gate.sh            # 全量（CI 用这个）
#   bash tools/test_gate.sh --fast     # 跳过 -race（本地改前端小改快跑用）
#
# 环境：TMPDIR 默认 /tmp；MOO_DATA 默认给一次性临时目录（与 moo-gate.sh 同口径，
# 避免 readme 磁盘缓存命中旧目录造成假失败）。
set -euo pipefail

cd "$(git rev-parse --show-toplevel 2>/dev/null || echo .)" || exit 1

FAST=0
while [ $# -gt 0 ]; do
  case "$1" in
    --fast) FAST=1 ;;
    -h | --help) sed -n '2,20p' "$0"; exit 0 ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
  shift
done

export TMPDIR="${TMPDIR:-/tmp}"
export MOO_DATA="${MOO_DATA:-$(mktemp -d /tmp/moo-test-gate.XXXXXX)}"
TIMEOUT="${MOO_TEST_TIMEOUT:-300s}"
RACE_PKGS="./internal/api ./internal/pipeline ./internal/operation ./internal/task"

step() { printf '\n[test-gate] ==> %s\n' "$1"; }

# ── 0 前端产物：web 包 go:embed all:dist，dist 缺失时 vet/test 直接编译失败 ──
if [ ! -f web/dist/index.html ]; then
  step "frontend build（web/dist 缺失，先构建供 go:embed）"
  ( cd frontend && { [ -d node_modules ] || npm ci; } && npm run build )
fi

step "go vet ./..."
go vet ./...

step "go test -shuffle=on（-timeout $TIMEOUT）"
go test -timeout "$TIMEOUT" -shuffle=on ./...

if [ "$FAST" -eq 1 ]; then
  echo "[test-gate] --fast：跳过 go test -race"
else
  step "go test -race（api / pipeline / operation / task）"
  go test -race -timeout "$TIMEOUT" $RACE_PKGS
fi

printf '\n[test-gate] TEST GATE ALL PASS\n'
