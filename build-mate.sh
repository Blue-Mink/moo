#!/bin/bash
# Moo Mate — 构建脚本（x86；图标复用 Moo，应用名 moo-mate）。
# 用法：bash build-mate.sh [x86|arm]
set -e
export COPYFILE_DISABLE=1

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
BUILD_DIR="$SCRIPT_DIR/build"
FNOS_DIR="$SCRIPT_DIR/fnos-mate"
FNPACK="$BUILD_DIR/fnpack"

info()  { echo -e "\033[0;32m[INFO]\033[0m $1"; }

# K2（2026-12-10）：简介文案防倒退。同一句多处维护（ui/config 无扩展名 + *.sc + manifest），
# 历史上漂移过一次（0.2.76 包内仍是"免上传"旧措辞）。构建前硬拦，漏扫无扩展名文件正是上次门 2 被拒的原因。
assert_no_stale_copy() {
    if grep -rIaE '免上传|不必上传' "$FNOS_DIR"; then
        error "包内仍有旧简介文案（免上传/不必上传）：见上列文件，改 ui/config 与 moo-mate.sc"
    fi
    grep -qa '无需上传 GitHub' "$FNOS_DIR/app/ui/config" \
        || error "ui/config 缺少新简介口径『无需上传 GitHub』"
}
error() { echo -e "\033[0;31m[ERROR]\033[0m $1" >&2; exit 1; }

# 2026-12-24 事故（issue #45）：fnpack 只校验证书 Subject O=fnOS，自签 `Moo Test`
# 也能通过 build，但 fnOS 1.2.1202 平台会校验到 `fnOS App Center CA` 信任链并拒装/拒升级。
# 发布构建必须在实际构建 HOME 下导入用户提供的飞牛官方开发者证书。
assert_official_signing_cert() {
    local cert_status issuer_block subject_block
    cert_status=$("$FNPACK" cert status 2>&1 || true)
    issuer_block=$(printf '%s\n' "$cert_status" | awk '/^Issuer:/{f=1;next} /^[^[:space:]]/{f=0} f')
    subject_block=$(printf '%s\n' "$cert_status" | awk '/^Subject:/{f=1;next} /^[^[:space:]]/{f=0} f')
    if ! printf '%s\n' "$issuer_block" | grep -q 'CN: fnOS App Center CA' || ! printf '%s\n' "$subject_block" | grep -q 'O: fnOS'; then
        printf '%s\n' "$cert_status" | head -25 >&2
        error "发布构建必须使用飞牛官方开发者证书（Issuer 段 CN: fnOS App Center CA，Subject 段 O: fnOS）；当前证书不受平台信任。请检查 HOME=$HOME，使用用户提供的 developer.key/developer.crt 执行 fnpack cert import（导入到实际构建 HOME 的 fnpack 配置）。"
    fi
    info "签名证书: $(printf '%s\n' "$cert_status" | awk '/SHA256:/{print $2; exit}')（fnOS App Center CA 信任链）"
}

# 产物脱敏自检：二进制不得内嵌构建机绝对路径（缺 -trimpath 时会内嵌；
# 该路径含本机用户名/工作区结构，公开 FPK 里不能出现）。
assert_clean_binary() {
    local bin="$1"
    [ -f "$bin" ] || error "产物缺失：$bin"
    if grep -aqF "$SCRIPT_DIR" "$bin"; then
        error "产物内嵌构建机路径（检查 -trimpath）：$bin"
    fi
}


assert_no_stale_copy

mkdir -p "$BUILD_DIR/tmp"

# fnpack 存在性（复用 Moo 的 build/fnpack）
[ -x "$FNPACK" ] || error "fnpack 缺失：$FNPACK（先跑一次 Moo 的 build.sh 下载）"
assert_official_signing_cert

# 版本号取自 manifest（单一事实源）
VERSION=$(awk -F'= *' '/^version[ \t]*=/ {gsub(/ /,"",$2); print $2; exit}' "$FNOS_DIR/manifest")
[ -n "$VERSION" ] || error "manifest 中未找到 version"
APP_VERSION="${MOO_MATE_VERSION:-$VERSION}"
TARGET="${1:-x86}"
info "Moo Mate v$VERSION (target=$TARGET)"

# Step 2: 构建 Go 二进制（x86；伴侣默认只打 x86）
info "构建 Go 二进制 (x86)..."
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.buildVersion=$APP_VERSION" -o "$BUILD_DIR/moo-mate-x86" ./cmd/moo-mate/
info "Go 构建完成"

# Step 3: 打包
pack_fpk() {
    local suffix="$1" server archline
    if [ "$suffix" = "arm" ]; then
        server="moo-mate-arm"; archline="arm"
    else
        server="moo-mate-x86"; archline="x86"
    fi
    info "打包 $suffix fpk (platform=$archline)..."
    local STAGING="$BUILD_DIR/tmp/fnos-mate-$suffix"
    rm -rf "$STAGING"
    cp -a "$FNOS_DIR" "$STAGING"
    sed -i "s/^platform[ \t]*=.*/platform        = $archline/" "$STAGING/manifest"
    assert_clean_binary "$BUILD_DIR/$server"
    cp "$BUILD_DIR/$server" "$STAGING/app/moo-mate"
    cd "$SCRIPT_DIR"
    "$FNPACK" build --directory "$STAGING"
    local OUT_FPK="$SCRIPT_DIR/moo-mate_${APP_VERSION}_${suffix}.fpk"
    mv "$SCRIPT_DIR/moo-mate.fpk" "$OUT_FPK" 2>/dev/null || true
    [ -f "$OUT_FPK" ] || error "FPK 未生成: $OUT_FPK"
    info "✅ 产物: $OUT_FPK ($(du -h "$OUT_FPK" | cut -f1))"
    sha256sum "$OUT_FPK"
}

case "$TARGET" in
    x86) pack_fpk x86 ;;
    arm)
        info "构建 Go 二进制 (arm64)..."
        GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.buildVersion=$APP_VERSION" -o "$BUILD_DIR/moo-mate-arm" ./cmd/moo-mate/
        pack_fpk arm ;;
    *) error "未知构建目标: $TARGET（可选 x86 / arm）" ;;
esac
