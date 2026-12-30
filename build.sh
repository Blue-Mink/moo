#!/bin/bash
# Moo — 构建脚本（x86_64 / arm64 双架构；0.6.303 起 arm 适配：
# 用法 bash build.sh [x86|arm|all]，默认 x86）
set -e
export COPYFILE_DISABLE=1

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
BUILD_DIR="$SCRIPT_DIR/build"
FNOS_DIR="$SCRIPT_DIR/fnos"
FNPACK="$BUILD_DIR/fnpack"

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[0;33m'; NC='\033[0m'
info()  { echo -e "${GREEN}[INFO]${NC} $1"; }
warn()  { echo -e "${YELLOW}[WARN]${NC} $1"; }
error() { echo -e "${RED}[ERROR]${NC} $1" >&2; exit 1; }

# 产物脱敏自检：二进制不得内嵌构建机绝对路径（缺 -trimpath 时会内嵌；
# 该路径含本机用户名/工作区结构，公开 FPK 里不能出现）。
assert_clean_binary() {
    local bin="$1"
    [ -f "$bin" ] || error "产物缺失：$bin"
    if grep -aqF "$SCRIPT_DIR" "$bin"; then
        error "产物内嵌构建机路径（检查 -trimpath）：$bin"
    fi
}


cleanup() { rm -rf "$BUILD_DIR/tmp"; }
trap cleanup EXIT

mkdir -p "$BUILD_DIR/tmp"

# ── 树卫生守卫（0.6.551）───────────────────────────────────────────────────
# 背景：本脚本有两步会重写「受版本控制」的生成物——
#   Step 0.5  internal/api/changelog_current.json（跟 moo.json 版本 + 日志）
#   Step 1.5  internal/reco/snapshots.json（联网抓取：generated_at / 下载量）
# 只要构建自己改脏了树，Go 就会在二进制里盖 vcs.modified=true，
# `go version -m` 显示 `...+dirty`（审计报告里像「工作树不干净」，实际是
# 构建自己写脏的）。对策三条：
#   1) 快照刷新改「显式开关」MOO_REFRESH_SNAPSHOTS=1（默认不动快照）；
#   2) 构建前后对比两个生成物的 sha256，被改写就报出文件名；
#   3) MOO_RELEASE=1 时要求工作树全净，且构建不得改写生成物（否则直接失败）。
# 发布构建的正确姿势（先 gen → 提交 → 再构建）：
#   MOO_REFRESH_SNAPSHOTS=1 bash build.sh x86    # 需要刷新快照时才跑
#   git add internal/reco/snapshots.json internal/api/changelog_current.json
#   git commit -m "..."                          # 生成物入库后树才干净
#   MOO_RELEASE=1 bash build.sh all              # 此时二进制不带 +dirty
# 2026-11-27（FIX_0566_0578 批次 1 复核遗漏）：补上 Step 0.6 会重写的内嵌下架清单快照。
# 此前只盯 changelog_current.json / snapshots.json，黑名单快照被重写时不进校验 →
# MOO_RELEASE=1 也发现不了，产物会带 +dirty。
GEN_TRACKED="internal/api/changelog_current.json internal/reco/snapshots.json internal/api/default_blacklist.json internal/api/csp_script_hash_gen.go"
IS_GIT=0; DIRTY_BEFORE=""; GEN_HASH_BEFORE=""
if command -v git >/dev/null 2>&1 && git -C "$SCRIPT_DIR" rev-parse --git-dir >/dev/null 2>&1; then
    IS_GIT=1
    DIRTY_BEFORE=$(git -C "$SCRIPT_DIR" status --porcelain | wc -l | tr -d ' ')
    GEN_HASH_BEFORE=$(cd "$SCRIPT_DIR" && sha256sum $GEN_TRACKED 2>/dev/null | awk '{print $1, $2}')
    if [ "${MOO_RELEASE:-0}" = "1" ] && [ "$DIRTY_BEFORE" != "0" ]; then
        error "MOO_RELEASE=1 要求干净工作树，当前仍有 $DIRTY_BEFORE 项改动（未提交 → 二进制带 vcs.modified=true/+dirty）。先提交或 stash 后重试。"
    fi
    [ "${MOO_RELEASE:-0}" = "1" ] && info "MOO_RELEASE=1：工作树干净，发布会话不带 +dirty"
fi
# N2 修复（2026-12-13）：非 git 环境里上面的守卫会整块跳过 → MOO_RELEASE=1 静默放行。
if [ "${MOO_RELEASE:-0}" = "1" ] && [ "$IS_GIT" != "1" ]; then
    error "MOO_RELEASE=1 需要 git 工作树（否则无法校验脏树/生成物，二进制可能带 +dirty）。请在 git checkout 内构建，或改用非发布模式。"
fi

# ── Step 0: fnpack ──────────────────────────────────────────────────────────
if [ ! -x "$FNPACK" ]; then
    info "fnpack 未找到，尝试下载..."
    curl -fsSL "https://static2.fnnas.com/fnpack/fnpack" -o "$FNPACK" && chmod +x "$FNPACK" \
        || { cp "$SCRIPT_DIR/../fnos-store/build/fnpack" "$FNPACK" 2>/dev/null && chmod +x "$FNPACK" \
        || error "fnpack 缺失且自动下载/拷贝失败，请手动放置到 $FNPACK"; }
fi

# 0.6.607：fnpack 1.3.3 起默认对 FPK 签名（对应 fnOS 1.2.1202 起的包签名校验）。
# 必须使用支持签名的 fnpack，否则产物恒定 unsigned，平台一旦收紧就会被拒装。
FNPACK_VER=$("$FNPACK" --help 2>/dev/null | awk '/^Version[ \t]/{print $2; exit}')
fnpack_signed() {
    case "$FNPACK_VER" in
        1.3.*|1.4.*|2.*) return 0 ;;
        *) return 1 ;;
    esac
}
# 2026-12-24 事故（issue #45）：fnpack 只校验证书 Subject O=fnOS，自签 `Moo Test`
# 也能通过 build，但 fnOS 1.2.1202 平台会校验到 `fnOS App Center CA` 信任链并拒装/拒升级。
# 发布构建必须在实际构建 HOME 下导入用户提供的飞牛官方开发者证书。
assert_official_signing_cert() {
    local cert_status issuer_block subject_block
    cert_status=$("$FNPACK" cert status 2>&1 || true)
    # 只校验 Issuer 段（不能整段 grep：自签证书把 Subject CN 写成同名即可绕过）。
    issuer_block=$(printf '%s\n' "$cert_status" | awk '/^Issuer:/{f=1;next} /^[^[:space:]]/{f=0} f')
    subject_block=$(printf '%s\n' "$cert_status" | awk '/^Subject:/{f=1;next} /^[^[:space:]]/{f=0} f')
    if ! printf '%s\n' "$issuer_block" | grep -q 'CN: fnOS App Center CA' || ! printf '%s\n' "$subject_block" | grep -q 'O: fnOS'; then
        printf '%s\n' "$cert_status" | head -25 >&2
        error "发布构建必须使用飞牛官方开发者证书（Issuer 段 CN: fnOS App Center CA，Subject 段 O: fnOS）；当前证书不受平台信任。请检查 HOME=$HOME，使用用户提供的 developer.key/developer.crt 执行 fnpack cert import（导入到实际构建 HOME 的 fnpack 配置）。"
    fi
    info "签名证书: $(printf '%s\n' "$cert_status" | awk '/SHA256:/{print $2; exit}')（fnOS App Center CA 信任链）"
}
if fnpack_signed; then
    info "fnpack $FNPACK_VER（支持包签名）"
    assert_official_signing_cert
else
    if [ "${MOO_RELEASE:-0}" = "1" ]; then
        error "发布构建（MOO_RELEASE=1）需要 fnpack 1.3.3+ 以产出自签名包，当前 $FNPACK_VER"
    fi
    warn "fnpack $FNPACK_VER 不支持包签名（需 1.3.3+），产物将为 unsigned"
fi

# 版本号取自 manifest（单一事实源，fnpack 硬约束整数格式）
VERSION=$(awk -F'= *' '/^version[ \t]*=/ {gsub(/ /,"",$2); print $2; exit}' "$FNOS_DIR/manifest")
[ -n "$VERSION" ] || error "manifest 中未找到 version"
# 应用内版本可带线标签（如 0.6.207-panel），FPK 文件名/Go Version 随之；
# 未设 MOO_APP_VERSION 时 = manifest 版本。
APP_VERSION="${MOO_APP_VERSION:-$VERSION}"
TARGET="${1:-x86}"
info "Moo v$VERSION (target=$TARGET, app=$APP_VERSION)"

# ── Step 0.5: 生成内嵌发布说明（0.6.311r：关于页卡片跟随最新版本日志）─────
# 单一事实源 = moo.json 顶层 version/changelog（每次发版同步更新）；
# 版本不匹配/文件缺失/解析失败 → 置空（卡片回落源条目，不阻塞构建）。
if command -v python3 >/dev/null 2>&1 && [ -f "$SCRIPT_DIR/moo.json" ]; then
    python3 - "$SCRIPT_DIR/moo.json" "$APP_VERSION" "$SCRIPT_DIR/internal/api/changelog_current.json" <<'PY'
import json, sys
src, ver, out = sys.argv[1], sys.argv[2], sys.argv[3]
text = ""
try:
    with open(src, encoding="utf-8") as f:
        m = json.load(f)["apps"]["moo"]
    if m.get("version") == ver:
        text = (m.get("changelog") or "").strip()
        # 0.6.326：顶层 changelog 已按协议去重口径清空（多版本说明只写
        # releases.<ver>.changelog，避免详情页多一条无版本条目）——顶层为空时
        # 回落该版本的 releases 节点，保证「关于」卡仍能内嵌本版日志。
        if not text:
            rel = (m.get("releases") or {}).get(ver) or {}
            text = (rel.get("changelog") or "").strip()
except Exception:
    text = ""
with open(out, "w", encoding="utf-8") as f:
    json.dump({"version": ver, "changelog": text}, f, ensure_ascii=False, indent=1)
    f.write("\n")
PY
    info "内嵌当前版本发布说明 -> internal/api/changelog_current.json"
else
    warn "python3 或 moo.json 缺失，跳过内嵌发布说明（关于页卡片回落源条目）"
fi

# ── Step 0.6: 内嵌下架黑名单快照（**默认关闭**，2026-11-28 用户令）─────────
# 用户令：「黑名单不要进内嵌快照」。理由：黑名单是运营内容（改文件即生效、
# 随时续期/撤下），塞进二进制会带来三个问题——① 每次续期都要重建发版；
# ② 运营清单与代码版本强耦合，同一版本号可能对应不同下架集合；
# ③ 测试/演示条目一旦被内嵌，会在 until 之前对所有用户生效。
# 现行设计：清单只走远端（多镜像 + 验签 + 10min TTL + last-known-good 落盘
# blacklist_last.json）；从未拉取成功时 fail-open（空清单，绝不误杀）。
# `internal/api/default_blacklist.json` 恒为空，只是 go:embed 的占位。
# 特殊场景确需出厂内置时显式开：MOO_EMBED_BLACKLIST=1（此时必须同步把
# 内嵌文件与仓库清单对齐，否则 TestBlacklistEmbeddedSnapshotIsEmpty 会 FAIL）。
if [ "${MOO_EMBED_BLACKLIST:-0}" = "1" ] && command -v python3 >/dev/null 2>&1 && [ -f "$SCRIPT_DIR/lists/blacklist.json" ]; then
    python3 - "$SCRIPT_DIR/lists/blacklist.json" "$SCRIPT_DIR/internal/api/default_blacklist.json" <<'PY'
import json, sys
src, dst = sys.argv[1], sys.argv[2]
try:
    with open(src, encoding="utf-8") as f:
        d = json.load(f)
except Exception as e:
    print("WARN 黑名单快照解析失败（保留现有内嵌副本）: %s" % e)
    raise SystemExit(0)
if not isinstance(d, dict) or "entries" not in d:
    print("WARN 黑名单快照缺 entries（保留现有内嵌副本）")
    raise SystemExit(0)
with open(dst, "w", encoding="utf-8") as f:
    json.dump(d, f, ensure_ascii=False, indent=1)
    f.write("\n")
PY
    info "内嵌下架黑名单快照 -> internal/api/default_blacklist.json"
elif [ "${MOO_EMBED_BLACKLIST:-0}" = "1" ]; then
    warn "已显式开启内嵌黑名单，但 lists/blacklist.json 或 python3 缺失，跳过"
else
    # 默认分支：这是**正常状态**（黑名单只走远端），不是缺件。
    info "跳过内嵌下架黑名单快照（默认：黑名单只走远端，出厂快照恒为空）"
fi

# ── Step 1: 构建前端 ────────────────────────────────────────────────────────
info "构建前端..."
if [ -d "$SCRIPT_DIR/frontend" ] && [ -f "$SCRIPT_DIR/frontend/package.json" ]; then
    cd "$SCRIPT_DIR/frontend"
    npm ci --silent
    npm run build
    cd "$SCRIPT_DIR"
    info "前端构建完成"
else
    warn "frontend/ 未就绪，跳过前端构建（web/ 使用现有产物或占位）"
fi

# ── Step 1.2: 生成 CSP 内联脚本哈希（0.6.686 后续批次 P1-3）───────────────
# 从 frontend/index.html 的内联 <script> 生成 internal/api/csp_script_hash_gen.go；
# 内容未变时字节不变（生成物入库）；改了内联脚本却漏提交重生成结果时，
# Step 1.5 末尾的 GEN_HASH 校验会发现生成物变化（发布模式直接报错）。
if [ -f "$SCRIPT_DIR/tools/gen_csp_hash.py" ]; then
    if command -v python3 >/dev/null 2>&1; then
        python3 "$SCRIPT_DIR/tools/gen_csp_hash.py" --out "$SCRIPT_DIR/internal/api/csp_script_hash_gen.go" \
            || error "生成 CSP 内联脚本哈希失败（tools/gen_csp_hash.py）"
    else
        warn "python3 不可用，沿用既有 csp_script_hash_gen.go（index.html 改过会失配）"
    fi
fi

# ── Step 1.5: 刷新固定推荐快照（0.6.314 C，构建期抓取；0.6.551 起改用显式开关）──
# gen_reco_snapshots.py 从三源（raw 主 + jsDelivr 备）抓取固定前三推荐
# （fnos-apps-store / fndepot / fn-knock）完整元数据 + README 全文 +
# 图标 base64 → internal/reco/snapshots.json（go:embed，必须早于 Step 2）。
# 离线 / 网络失败 / python3 缺失 → 保留仓库已有快照，不阻塞构建。
# 0.6.551：默认【不】刷新。该文件受版本控制，且天生不幂等（generated_at=当下、
# download_count 实时）——默认刷新等于「每次构建都把树写脏」，二进制必然带
# vcs.modified=true（+dirty）。需要更新快照时显式开：
#   MOO_REFRESH_SNAPSHOTS=1 bash build.sh x86
# 跑完把 internal/reco/snapshots.json 提交，之后的发布构建就干净了。
# （MOO_SKIP_GEN=1 仍兼容，等价于不刷新。）
if [ "${MOO_REFRESH_SNAPSHOTS:-0}" != "1" ] || [ "${MOO_SKIP_GEN:-0}" = "1" ]; then
    info "跳过固定推荐快照刷新（默认：构建不改动受版本控制的 snapshots.json）"
    info "  需要刷新时：MOO_REFRESH_SNAPSHOTS=1 bash build.sh $TARGET 然后提交该文件"
elif command -v python3 >/dev/null 2>&1 && [ -f "$SCRIPT_DIR/gen_reco_snapshots.py" ]; then
    if python3 "$SCRIPT_DIR/gen_reco_snapshots.py" --out "$SCRIPT_DIR/internal/reco/snapshots.json"; then
        info "固定推荐快照已刷新 -> internal/reco/snapshots.json（记得提交）"
    else
        warn "固定推荐快照刷新失败（保留仓库已有文件）——见上方脚本输出"
    fi
else
    warn "python3 或 gen_reco_snapshots.py 缺失，跳过固定推荐快照刷新"
fi

# ── 生成物守卫（0.6.551）：go build 之前必须确认「生成步骤没把树写脏」─────
# 放在 Step 2 之前，是为了不让一个注定带 +dirty 的二进制被打包出去。
if [ "$IS_GIT" = "1" ]; then
    GEN_HASH_NOW=$(cd "$SCRIPT_DIR" && sha256sum $GEN_TRACKED 2>/dev/null | awk '{print $1, $2}')
    if [ "$GEN_HASH_NOW" != "$GEN_HASH_BEFORE" ]; then
        CHANGED=$(diff <(echo "$GEN_HASH_BEFORE") <(echo "$GEN_HASH_NOW") | awk '/^>/{print $3}' | tr '\n' ' ')
        if [ "${MOO_RELEASE:-0}" = "1" ]; then
            error "构建改写了受版本控制的生成物：${CHANGED}——MOO_RELEASE=1 不允许（二进制会带 +dirty）。先提交这些生成物再重建。"
        fi
        warn "构建改写了受版本控制的生成物：${CHANGED}"
        warn "  → 产物将带 vcs.modified=true（审计显示 +dirty）；只可本地联调，交付前须提交或还原后重建。"
    else
        info "树卫生：生成步骤未改动受版本控制的文件"
    fi
fi

# ── Step 2: 构建 Go 二进制（x86 + arm64，0.6.303 起 arm 适配）──────────────
info "构建 Go 二进制 (x86)..."
# -s -w：剥离符号表+DWARF（0.6.304 起 FPK 精简）：二进制 15.6M→11.1M，
# 运行时行为零变化，panic 堆栈仍带函数名+文件:行（.gopclntab 不剥，已实测）。
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.Version=$APP_VERSION -X moo/internal/config.appName=${MOO_APP_NAME:-moo}" -o "$BUILD_DIR/moo-server-x86" ./cmd/server/
info "构建 Go 二进制 (arm64)..."
GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.Version=$APP_VERSION -X moo/internal/config.appName=${MOO_APP_NAME:-moo}" -o "$BUILD_DIR/moo-server-arm" ./cmd/server/
info "Go 构建完成"

# ── Step 3: 打包 FPK（pack_fpk <x86|arm>；arm 包 manifest platform=arm）────
TARGET="${1:-x86}"
# 0.6.389：fnpack 1.2.4 用 Go 默认 gzip（≈-6）压缩 app.tgz，比 gzip -9 大约 3%。
# 这里解包后按 gzip -9 -n 重压，并把 manifest 的 checksum 改成新 app.tgz 的
# md5——fnpack 的 checksum 就是 app.tgz 的 md5，不更新会被 AppCenter 判校验失败。
# 只改变压缩率，文件内容、权限、成员数全部保持原样。
# ⚠️ 0.6.607：fnpack 1.3.3+ 会签名（META-INF/checksums.json 记录每个文件的
# sha256）。重压缩 app.tgz 会改变哈希 → 签名立即失效（平台判 invalid）。
# 因此 1.3.3+ 跳过本函数，改用 fnpack 自带压缩（体积 +3% 左右）。
repack_fpk() {
    local fpk="$1"
    local tmp="$BUILD_DIR/tmp/repack"
    local before after md5 inner_count
    rm -rf "$tmp"; mkdir -p "$tmp/outer" "$tmp/inner"
    before=$(stat -c%s "$fpk")
    local inner_entries=() outer_entries=()
    mapfile -t outer_entries < <(tar -tzf "$fpk" | sed 's#/.*##' | awk '!seen[$0]++')
    tar -xzf "$fpk" -C "$tmp/outer" -p
    mapfile -t inner_entries < <(tar -tzf "$tmp/outer/app.tgz" | sed 's#/.*##' | awk '!seen[$0]++')
    inner_count=$(tar -tzf "$tmp/outer/app.tgz" | wc -l)
    tar -xzf "$tmp/outer/app.tgz" -C "$tmp/inner" -p
    ( cd "$tmp/inner" && tar -cf - -- "${inner_entries[@]}" | gzip -9 -n > "$tmp/outer/app.tgz.new" )
    mv "$tmp/outer/app.tgz.new" "$tmp/outer/app.tgz"
    md5=$(md5sum "$tmp/outer/app.tgz" | cut -d' ' -f1)
    sed -i -E "s/^(checksum[[:space:]]*=).*/\1 $md5/" "$tmp/outer/manifest"
    ( cd "$tmp/outer" && tar -cf - -- "${outer_entries[@]}" | gzip -9 -n > "$tmp/fpk.new" )
    [ "$(tar -tzf "$tmp/fpk.new" | wc -l)" = "$(tar -tzf "$fpk" | wc -l)" ] || error "FPK 重压缩后成员数不一致"
    [ "$(tar -tzf "$tmp/outer/app.tgz" | wc -l)" = "$inner_count" ] || error "app.tgz 重压缩后成员数不一致"
    gzip -t "$tmp/fpk.new" || error "FPK 重压缩后 gzip 校验失败"
    grep -q "checksum[[:space:]]*=[[:space:]]*$md5" "$tmp/outer/manifest" || error "manifest checksum 未更新"
    mv "$tmp/fpk.new" "$fpk"
    after=$(stat -c%s "$fpk")
    info "FPK 重压缩: $before → $after 字节（节省 $((before-after))）"
    rm -rf "$tmp"
}

pack_fpk() {
    local suffix="$1" server archline
    if [ "$suffix" = "arm" ]; then
        server="moo-server-arm"; archline="arm"
    else
        server="moo-server-x86"; archline="x86"
    fi
    info "打包 $suffix fpk (platform=$archline)..."
    local STAGING="$BUILD_DIR/tmp/fnos-$suffix"
    mkdir -p "$BUILD_DIR/tmp"
    rm -rf "$STAGING"
    cp -a "$FNOS_DIR" "$STAGING"
    # manifest platform 单一事实源=x86；arm 包在 staging 里改写（不动源文件）
    sed -i "s/^platform[ \t]*=.*/platform        = $archline/" "$STAGING/manifest"

    assert_clean_binary "$BUILD_DIR/$server"
    cp "$BUILD_DIR/$server" "$STAGING/app/moo-server"
    # 0.6.304 起：不再把 web/ 打进 app.tgz。前端经 web/embed.go 的 go:embed
    # 全量内嵌进二进制（server.go 无磁盘回退分支），FPK 里的 web/ 目录自 0.6.258
    # 引入 embed 起即死重（运行态从未读取）。去掉后 app.tgz −1.2M、FPK −368KB。

    cd "$SCRIPT_DIR"
    "$FNPACK" build --directory "$STAGING"
    local OUT_FPK="$SCRIPT_DIR/moo_${APP_VERSION}_${suffix}.fpk"
    mv "$SCRIPT_DIR/moo.fpk" "$OUT_FPK" 2>/dev/null || true
    [ -f "$OUT_FPK" ] || error "FPK 未生成: $OUT_FPK"
    if fnpack_signed; then
        info "跳过 FPK 重压缩：fnpack $FNPACK_VER 已对包签名，重压缩会使签名失效"
        tar -tzf "$OUT_FPK" | grep -qx 'META-INF/signature.json' || error "fnpack 未生成签名（META-INF/signature.json 缺失；检查开发者证书）"
        tar -tzf "$OUT_FPK" | grep -qx 'META-INF/checksums.json' || error "fnpack 未生成 checksums.json"
    else
        repack_fpk "$OUT_FPK"
    fi
    info "✅ 产物: $OUT_FPK ($(du -h "$OUT_FPK" | cut -f1))"
    sha256sum "$OUT_FPK"
}
case "$TARGET" in
    x86) pack_fpk x86 ;;
    arm) pack_fpk arm ;;
    all) pack_fpk x86; pack_fpk arm ;;
    *)   error "未知构建目标: $TARGET（可选 x86 / arm / all）" ;;
esac

# ── 收尾自检（0.6.551）：把「本次构建有没有写脏树」与「二进制 VCS 戳记」──────
# 直接打在终端上，免得下次又在审计报告里才看见 +dirty。
if [ "$IS_GIT" = "1" ]; then
    DIRTY_AFTER=$(git -C "$SCRIPT_DIR" status --porcelain | wc -l | tr -d ' ')
    info "工作树改动项：构建前 $DIRTY_BEFORE → 构建后 $DIRTY_AFTER"
    if [ "$DIRTY_AFTER" != "$DIRTY_BEFORE" ]; then
        if [ "${MOO_RELEASE:-0}" = "1" ]; then
            error "发布构建改动了工作树（$DIRTY_BEFORE → $DIRTY_AFTER）：先把生成物提交/还原后重建。"
        fi
        warn "构建新增了 $((DIRTY_AFTER - DIRTY_BEFORE)) 项工作树改动（见上，通常是生成物）"
    fi
    VCS_STAMP=$(go version -m "$BUILD_DIR/moo-server-x86" 2>/dev/null | awk '/^[[:space:]]*mod[[:space:]]/{print $3; exit}')
    if [ -n "$VCS_STAMP" ]; then
        info "二进制模块戳记：$VCS_STAMP"
        case "$VCS_STAMP" in
            *+dirty*)
                if [ "${MOO_RELEASE:-0}" = "1" ]; then
                    error "发布构建产出了 +dirty 二进制（vcs.modified=true）：检查工作树/生成物后重建。"
                fi
                warn "该二进制带 +dirty（vcs.modified=true）：只可本地联调，不要当发布产物交付。";;
        esac
    fi
fi
