#!/bin/sh
# =============================================================================
# moo-upgrade-0652.sh — 把旧版 Moo（如 0.6.579）就地升级到 0.6.652
#
# 为什么需要它：fnOS 1.2.1202 起，未签名/自签无效包的 update/task 必须携带
# 包指纹（signatureConfirmation），否则 daemon 以 10900 拒绝；应用内自更新
# 表现为「无法确认操作结果: app center 已不再持有该升级任务」。
# 0.6.579 缺少该参数，0.6.652 已修。本脚本用正确参数替旧版完成一次升级。
#
# 用法：
#   sudo sh moo-upgrade-0652.sh                    # 下载→校验→备份→升级→验收
#   sudo sh moo-upgrade-0652.sh --dry-run          # 预演：下载/暂存/查指纹，不提交升级
#   sudo sh moo-upgrade-0652.sh --fpk=/path/x.fpk  # 用本地安装包（跳过下载；sha 不符即中止）
#   sudo sh moo-upgrade-0652.sh --force            # 同版本也继续（配合 --dry-run 可复测）
#
# 安全保证：
#   - 不卸载、不清数据；只替换程序，数据目录原样保留
#   - 升级前备份数据目录（归档可读才算成功）
#   - sha256 不符 / daemon 要签名确认却没给指纹 → 立即中止
#   - 当前版本高于 0.6.652 时拒绝执行（绝不降级）
# =============================================================================
set -eu

VER="0.6.652"
SHA_X86="24f60fa4ba17d22f06dcd017dde113eeb766a6e310aff56a9ea475e37152ce16"
SHA_ARM="8e97c3d592a4df3396bf55e6b44deea3a5a23ea8bf474e18822152fa08554df6"
REL="https://github.com/Blue-Mink/moo/releases/download/v${VER}"
SOCK="/var/run/com.trim.app.center.sock"

DRY=0
FORCE=0
FPK_IN=""
for a in "$@"; do
  case "$a" in
    --dry-run) DRY=1 ;;
    --force)   FORCE=1 ;;
    --fpk=*)   FPK_IN="${a#--fpk=}" ;;
    -h|--help) sed -n '2,21p' "$0" 2>/dev/null || true; exit 0 ;;
    *) printf '未知参数: %s（支持 --dry-run / --fpk=/path/to.fpk）\n' "$a"; exit 2 ;;
  esac
done

log() { printf '%s %s\n' "$(date '+%H:%M:%S')" "$*"; }
die() { log "错误: $*"; exit 1; }

[ "$(id -u)" = "0" ] || die "需要 root：sudo sh $0"
for c in curl python3 tar sha256sum awk; do
  command -v "$c" >/dev/null 2>&1 || die "缺少命令: $c"
done
[ -S "$SOCK" ] || die "找不到应用中心 socket: $SOCK（这台机器是 fnOS 吗？）"

case "$(uname -m)" in
  x86_64|amd64)  ARCH="x86"; SHA="$SHA_X86" ;;
  aarch64|arm64) ARCH="arm"; SHA="$SHA_ARM" ;;
  *) die "不支持的架构: $(uname -m)" ;;
esac

# ---- 定位已安装的 Moo 与数据目录（不假设 /vol1）-----------------------------
APP_DIR=""
for d in /vol*/@appcenter/moo /usr/local/apps/@appcenter/moo /vol*/apps/@appcenter/moo; do
  if [ -x "$d/moo-server" ]; then APP_DIR="$d"; break; fi
done
[ -n "$APP_DIR" ] || die "未找到已安装的 Moo（/vol*/@appcenter/moo/moo-server）。本脚本只做升级，不负责新装。"
DATA=""
for d in /vol*/@appdata/moo; do
  if [ -d "$d" ]; then DATA="$d"; break; fi
done
[ -n "$DATA" ] || die "未找到数据目录 /vol*/@appdata/moo"
APP_SOCK="$APP_DIR/app.sock"

# ---- 当前版本（优先 manifest，其次运行态 API）------------------------------
cur=""
if [ -f "$APP_DIR/manifest" ]; then
  cur=$(sed -n 's/^[[:space:]]*version[[:space:]]*=[[:space:]]*//p' "$APP_DIR/manifest" | head -1 | tr -d '[:space:]') || true
fi
if [ -z "$cur" ] && [ -S "$APP_SOCK" ]; then
  cur=$(curl -s -m 10 --unix-socket "$APP_SOCK" \
        -H "X-Trim-Isadmin: true" -H "X-Moo-Admin: 1" \
        "http://127.0.0.1/app/moo/api/about" 2>/dev/null \
        | grep -o '"version"[[:space:]]*:[[:space:]]*"[^"]*"' | head -1 | sed 's/.*"\([^"]*\)"$/\1/') || true
fi
log "安装目录: $APP_DIR"
log "数据目录: $DATA"
log "当前版本: ${cur:-未知}   目标版本: $VER   架构: $ARCH"

ver_gt() { # $1 > $2 ?
  [ "$1" = "$2" ] && return 1
  awk -v a="$1" -v b="$2" 'BEGIN{
    na=split(a,x,"."); nb=split(b,y,"."); n=(na>nb?na:nb);
    for(i=1;i<=n;i++){ if((x[i]+0)>(y[i]+0)) exit 0; if((x[i]+0)<(y[i]+0)) exit 1 }
    exit 1 }'
}
if [ -z "$cur" ]; then
  log "警告: 无法读取当前版本（manifest 与运行态 API 都不可用）"
  if [ "$FORCE" = "0" ]; then die "为避免误操作已中止；确认要升级请加 --force。"; fi
else
  if [ "$cur" = "$VER" ] && [ "$FORCE" = "0" ]; then log "已经是 $VER，无需升级（如需重装同版本加 --force）。"; exit 0; fi
  if ver_gt "$cur" "$VER"; then die "当前 $cur 高于 $VER，拒绝降级。"; fi
fi

# ---- 磁盘空间检查（备份需要空间）-------------------------------------------
avail_mb=$(df -Pm "$(dirname "$DATA")" 2>/dev/null | awk 'NR==2{print $4}')
if [ -n "$avail_mb" ] && [ "$avail_mb" -lt 200 ]; then
  die "剩余空间不足（${avail_mb}MB < 200MB），请先清理再试。"
fi

# ---- 安装包：指定路径只校验不下载；否则在 700 权限临时目录内下载 ------------
if [ -n "$FPK_IN" ]; then
  [ -f "$FPK_IN" ] || die "指定的安装包不存在: $FPK_IN"
  FPK="$FPK_IN"
  actual=$(sha256sum "$FPK" | cut -d' ' -f1)
  [ "$actual" = "$SHA" ] || die "指定的包 sha256 不符（期望 $SHA，实际 $actual），已中止，未做任何修改。"
  log "使用指定安装包: $FPK（sha256 校验通过）"
else
  WORKDIR=$(mktemp -d /tmp/moo-upg.XXXXXX 2>/dev/null) || die "无法创建临时目录"
  chmod 700 "$WORKDIR"
  FPK="$WORKDIR/moo_${VER}_${ARCH}.fpk"
  ok=0
  for prefix in "" "https://gh-proxy.com/" "https://ghproxy.net/" "https://edgeone.gh-proxy.org/"; do
    url="${prefix}${REL}/moo_${VER}_${ARCH}.fpk"
    log "下载: $url"
    if curl -fL --connect-timeout 15 -m 900 --retry 2 -o "${FPK}.part" "$url" 2>/dev/null; then
      mv "${FPK}.part" "$FPK"; ok=1; break
    fi
    rm -f "${FPK}.part"
  done
  [ "$ok" = "1" ] || die "下载失败。请手动下载 ${REL}/moo_${VER}_${ARCH}.fpk，再用 --fpk=<路径> 重跑。"
  actual=$(sha256sum "$FPK" | cut -d' ' -f1)
  [ "$actual" = "$SHA" ] || die "sha256 不符（期望 $SHA，实际 $actual），已中止，未做任何修改。"
fi
log "sha256 校验通过：$(wc -c < "$FPK") 字节  $(printf '%s' "$SHA" | cut -c1-16)…"

# ---- 备份数据目录（归档可读才算成功）---------------------------------------
BK="$(dirname "$DATA")/_upgrade_backup/moo-bak-$(date +%Y%m%d-%H%M%S).tar.gz"
if [ "$DRY" = "1" ]; then
  log "dry-run：跳过数据备份（不提交升级；安装包仍会下载/校验到临时目录）"
else
  mkdir -p "$(dirname "$BK")"
  # cache/ 是图标 / README / 详情缓存，可重建；排除后备份从 ~250MB 降到 ~15MB
  tar czf "$BK" -C "$(dirname "$DATA")" --exclude='cache' "$(basename "$DATA")" --warning=no-file-changed 2>/dev/null || true
  if ! tar tzf "$BK" >/dev/null 2>&1; then
    log "首次备份不完整（日志等在写入），重试…"
    tar czf "$BK" -C "$(dirname "$DATA")" --exclude='cache' "$(basename "$DATA")" 2>/dev/null || true
    tar tzf "$BK" >/dev/null 2>&1 || die "备份失败，为安全起见中止（未做任何修改）。"
  fi
  log "数据已备份: $BK（$(wc -c < "$BK") 字节，已排除可重建 cache）"
fi

# ---- 通过应用中心 daemon 就地升级（复刻 0.6.652 的调用链）------------------
OLD_PID=$(ps -eo pid,args 2>/dev/null | grep -F "moo-server" | grep -v grep | awk '{print $1}' | head -1) || true
log "升级前 PID: ${OLD_PID:-未找到}"
if [ "$DRY" = "0" ]; then
  log "待安装: $(basename "$FPK")  $(wc -c < "$FPK") 字节  sha256 $(printf '%s' "$SHA" | cut -c1-16)…"
  log "3 秒后提交升级（Ctrl-C 可中止）…"
  sleep 3
fi
log "提交升级任务（暂存 → 签名确认 → update/task）…"
run_upgrade() {
MOO_DRY="$DRY" MOO_VER="$VER" python3 - "$SOCK" "$FPK" <<'PY'
import json, os, socket, sys, time

sock_path, fpk = sys.argv[1], sys.argv[2]
dry = os.environ.get("MOO_DRY", "0") == "1"
target = os.environ.get("MOO_VER", "")

def call(path, body, timeout=180):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(timeout)
    s.connect(sock_path)
    data = json.dumps(body).encode()
    req = ("POST %s HTTP/1.1\r\nHost: localhost\r\n"
           "Content-Type: application/json\r\nContent-Length: %d\r\n"
           "Connection: close\r\n\r\n" % (path, len(data))).encode() + data
    s.sendall(req)
    buf = b""
    while True:
        chunk = s.recv(65536)
        if not chunk:
            break
        buf += chunk
    s.close()
    head, _, rest = buf.partition(b"\r\n\r\n")
    if b"chunked" in head.lower():
        out = b""
        while rest:
            line, _, r2 = rest.partition(b"\r\n")
            try:
                n = int(line.strip(), 16)
            except Exception:
                break
            if n == 0:
                break
            out += r2[:n]
            rest = r2[n + 2:]
        rest = out
    j = json.loads(rest or b"{}")
    if isinstance(j, dict) and j.get("code") not in (None, 0):
        raise RuntimeError("%s -> code=%s msg=%s" % (path, j.get("code"), j.get("msg")))
    return j.get("data") if isinstance(j.get("data"), dict) else j

# 1) 暂存（让应用中心自己解包并登记包）
r = call("/rpc/v1/download/task", {"packageSourceType": "file", "path": fpk})
tid = r.get("downloadTaskId") or ""
if not tid:
    sys.exit("暂存失败：应用中心未返回任务 ID")
print("  暂存任务:", tid)
st = {}
for _ in range(180):
    st = call("/rpc/v1/download/status", {"downloadTaskId": tid})
    if st.get("status") == 2:
        break
    if st.get("status") not in (0, 1, None):
        sys.exit("暂存失败: %s" % st)
    time.sleep(2)
else:
    sys.exit("暂存超时（/rpc/v1/download/status 120 次未完成）")

app_name = st.get("appName") or ""
ver = st.get("version") or ""
ptype = st.get("packageType") or "path"
if not app_name or not ver:
    sys.exit("应用中心未能识别安装包的应用名/版本，已中止")
if st.get("installed") is False:
    sys.exit("应用中心确认 %s 未安装，已中止（本脚本只升级，不新装）" % app_name)
print("  暂存完成: %s  app=%s  version=%s" % (st.get("path"), app_name, ver))
if target and ver != target:
    print("  注意：包内版本 %s 与脚本目标 %s 不同，以包内版本为准" % (ver, target))

# 2) 升级前检查：安装卷 + 签名核验
info = call("/rpc/v1/update/info", {
    "appName": app_name, "updateVersion": ver,
    "packageType": ptype, "language": "zh-CN",
})
vol = (info.get("wizardInfo") or {}).get("installedVolumeID") or 0
if vol <= 0:
    sys.exit("无法确定安装卷（installedVolumeID=%s），已中止" % vol)
pv = info.get("packageVerification") or {}
sp = {"agreedToProtocol": True, "installVolumeID": vol,
      "dataVolumeId": vol, "immediateStart": False}
if pv.get("requiresConfirmation"):
    fp = pv.get("fingerprint") or ""
    if not fp:
        sys.exit("应用中心要求签名确认但未返回包指纹，已中止（不盲目提交）")
    sp["signatureConfirmation"] = fp
    print("  签名核验: status=%s reason=%s" % (pv.get("status"), pv.get("reason")))
    print("  签名确认指纹:", fp)
else:
    print("  签名核验: 无需人工确认")

if dry:
    print("  [dry-run] 已完成暂存与签名查询，未提交 update/task")
    sys.exit(0)

# 3) 提交就地升级
r = call("/rpc/v1/update/task", {
    "appName": app_name, "updateVersion": ver,
    "packageType": ptype,
    "systemParameters": sp, "customParameters": [], "language": "zh-CN",
})
task = r.get("taskId") or ""
if not task:
    sys.exit("升级任务提交失败：无 taskId")
print("  升级任务:", task)
for _ in range(300):
    time.sleep(4)
    s2 = call("/rpc/v1/common/status", {"taskId": task})
    code = s2.get("status")
    if code == 2:
        print("  升级任务完成")
        break
    if code not in (0, 1, None):
        sys.exit("升级失败: %s" % s2)
else:
    sys.exit("升级任务超时（请到飞牛应用中心任务列表查看）")
PY
}
if ! run_upgrade; then
  log "升级流程中断或失败（上面的输出是应用中心返回）。"
  log "  · 任务可能已提交：请到「飞牛应用中心 → 任务列表」查看"
  log "  · 日志：$DATA/moo.log 末尾"
  if [ -f "${BK:-}" ]; then log "  · 数据备份：$BK"; else log "  · 数据备份：无（--dry-run 未备份）"; fi
  exit 1
fi

if [ "$DRY" = "1" ]; then
  log "--dry-run 完成：未提交升级（运行态未改变；/tmp 与 appcenter-downloads 留暂存痕迹）"
  exit 0
fi

# ---- 验收 -------------------------------------------------------------------
log "等待商店重启…"
newpid=""
newver=""
tries=0
while [ "$tries" -lt 20 ]; do
  sleep 3
  tries=$((tries+1))
  newver=""
  if [ -f "$APP_DIR/manifest" ]; then
    newver=$(sed -n 's/^[[:space:]]*version[[:space:]]*=[[:space:]]*//p' "$APP_DIR/manifest" | head -1 | tr -d '[:space:]') || true
  fi
  if [ "$newver" = "$VER" ]; then
    newpid=$(ps -eo pid,args 2>/dev/null | grep -F "moo-server" | grep -v grep | awk '{print $1}' | head -1) || true
    [ -n "$newpid" ] && break
  fi
done
apiver=""
if [ -S "$APP_SOCK" ]; then
  apiver=$(curl -s -m 10 --unix-socket "$APP_SOCK" \
    -H "X-Trim-Isadmin: true" -H "X-Moo-Admin: 1" \
    "http://127.0.0.1/app/moo/api/about" 2>/dev/null \
    | grep -o '"version"[[:space:]]*:[[:space:]]*"[^"]*"' | head -1 | sed 's/.*"\([^"]*\)"$/\1/') || true
fi
log "结果：PID=${newpid:-未找到}（升级前 ${OLD_PID:-?}）  manifest=${newver:-未知}  API=${apiver:-未知}"
if [ -n "$OLD_PID" ] && [ "$newpid" = "$OLD_PID" ]; then
  die "进程 PID 未变化（$newpid），升级可能未生效；请查看飞牛应用中心任务列表。"
fi
if [ "$newver" = "$VER" ] && { [ -z "$apiver" ] || [ "$apiver" = "$VER" ]; }; then
  log "升级成功：${cur:-旧版} -> $VER；数据目录保留；备份见上方路径。"
  log "提示：首次冷启动有几秒目录重建期，源/卡片数短暂偏低属正常。"
  exit 0
fi
die "版本未确认变为 $VER。请查看飞牛应用中心任务列表，或 $DATA/moo.log 末尾日志。"



