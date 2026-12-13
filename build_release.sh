#!/usr/bin/env bash
# build_release.sh — 发版构建唯一入口（2026-12-13 起）
#
# 背景：0.6.652/0.6.666 均因「先构建、后提交」产出 +dirty 二进制（vcs.modified=true），
# 与公开 tag 不可复现。build.sh 的 MOO_RELEASE=1 守卫早已存在，但发版时没人设置它。
# 本脚本把「干净树 + 发布模式 + 产物复核」固化成一条命令：
#
#   bash build_release.sh            # 双架构
#   bash build_release.sh x86        # 单架构
#   bash build_release.sh --check    # 只做预检，不构建
#
# 正确顺序：改代码 → 提交 → 跑本脚本 → 打 tag / 发布。
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$SCRIPT_DIR" || exit 1

TARGET="${1:-all}"
CHECK_ONLY=0
[ "$TARGET" = "--check" ] && CHECK_ONLY=1 && TARGET="all"

err() { echo "[build_release] ERROR: $*" >&2; exit 1; }
info() { echo "[build_release] $*"; }

command -v git >/dev/null 2>&1 || err "缺少 git"
git -C "$SCRIPT_DIR" rev-parse --git-dir >/dev/null 2>&1 || err "不在 git 工作树内（无法校验脏树/版本）"

HEAD_SHA=$(git rev-parse HEAD) || err "读取 HEAD 失败"
if ! STATUS_OUT=$(git status --porcelain); then
    err "git status 失败（无法判定工作树是否干净）"
fi
DIRTY=$(printf '%s\n' "$STATUS_OUT" | sed '/^$/d' | wc -l | tr -d ' ')
if [ "$DIRTY" != "0" ]; then
    echo "[build_release] 当前未提交改动：" >&2
    git status --short >&2
    err "工作树不干净（$DIRTY 项）。先提交（含生成物）再构建；发布二进制必须能从 tag 复现。"
fi
info "工作树干净：HEAD=$HEAD_SHA"

VER=$(sed -n 's/^version[[:space:]]*=[[:space:]]*//p' fnos/manifest 2>/dev/null | head -1)
[ -n "$VER" ] || err "读不到 fnos/manifest 的 version"
info "目标版本：$VER，目标架构：$TARGET"

if [ "$CHECK_ONLY" = "1" ]; then
    info "--check 通过：可以执行 MOO_RELEASE=1 构建"
    exit 0
fi

MOO_RELEASE=1 bash build.sh "$TARGET" || err "build.sh 失败（发布模式）"

fail=0
for arch in x86 arm; do
    case "$TARGET" in x86) [ "$arch" = "x86" ] || continue;; arm) [ "$arch" = "arm" ] || continue;; esac
    BIN="$SCRIPT_DIR/build/moo-server-$arch"
    FPK="$SCRIPT_DIR/moo_${VER}_${arch}.fpk"
    [ -f "$BIN" ] || { echo "[build_release] 缺少 $BIN" >&2; fail=1; continue; }
    [ -f "$FPK" ] || { echo "[build_release] 缺少 $FPK" >&2; fail=1; continue; }

    STAMP=$(go version -m "$BIN" 2>/dev/null) || { echo "[build_release] go version -m 失败：$BIN" >&2; fail=1; continue; }
    MOD=$(printf '%s\n' "$STAMP" | awk '/^[[:space:]]*mod[[:space:]]/{print $3; exit}')
    REV=$(printf '%s\n' "$STAMP" | awk -F= '/vcs.revision=/{print $2; exit}')
    MODIFIED=$(printf '%s\n' "$STAMP" | awk -F= '/vcs.modified=/{print $2; exit}')

    case "$MOD" in *+dirty*) echo "[build_release] $arch 模块版本带 +dirty：$MOD" >&2; fail=1;; esac
    if [ -z "$REV" ]; then
        echo "[build_release] $arch 缺少 vcs.revision（GOFLAGS=-buildvcs=false?）→ 不可复现" >&2; fail=1
    elif [ "${REV:0:${#HEAD_SHA}}" != "$HEAD_SHA" ]; then
        echo "[build_release] $arch vcs.revision=$REV != HEAD=$HEAD_SHA" >&2; fail=1
    fi
    if [ "$MODIFIED" != "false" ]; then
        echo "[build_release] $arch vcs.modified=${MODIFIED:-<缺失>}（必须 false）" >&2; fail=1
    fi

    SHA=$(sha256sum "$FPK" | awk '{print $1}')
    SIZE=$(stat -c %s "$FPK")
    info "$arch OK: $FPK  ${SIZE} B  sha256=$SHA  module=$MOD  revision=$REV"
done

[ "$fail" = "0" ] || err "产物复核失败（见上）"
info "全部通过：产物可发布（记得 .sha256/.minisig 与索引跟版）"
