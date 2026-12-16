#!/usr/bin/env python3
"""FPK 只读预检：按飞牛官方开发文档检查包结构、manifest、权限/资源、入口、向导与签名。

用法:
  python3 fpk_preflight.py <app.fpk> [更多.fpk ...] [--json]

只读：不修改包、不安装、不联网。退出码 0=通过(可有警告)，1=有错误。
"""
from __future__ import annotations
import argparse, hashlib, io, json, re, struct, sys, tarfile

SCOPES = {
    "trim.file.sharedAccess", "trim.file.userAccess", "trim.file.userAcl",
    "trim.file.path", "trim.system.getPlatformConfig", "trim.app.center",
}
ENTRY_TYPES = {"iframe", "url"}
WIZARD_TYPES = {"text", "password", "radio", "checkbox", "select", "switch", "tips", "file"}
REQUIRED_MANIFEST = ["appname", "version", "display_name", "desc", "source", "platform"]
RECOMMENDED_MANIFEST = ["maintainer", "maintainer_url", "os_min_version"]
CMD_SCRIPTS = ["install_init", "install_callback", "main", "upgrade_init",
               "upgrade_callback", "uninstall_init", "uninstall_callback",
               "config_init", "config_callback"]
BOOL_KEYS = {"ctl_stop", "checkport", "disable_authorization_path"}


class Report:
    def __init__(self, path):
        self.path = path
        self.errors, self.warnings, self.infos = [], [], []

    def err(self, m): self.errors.append(m)
    def warn(self, m): self.warnings.append(m)
    def info(self, m): self.infos.append(m)

    @property
    def ok(self): return not self.errors


def parse_manifest(raw: bytes, rep: Report):
    try:
        text = raw.decode("utf-8-sig")
    except UnicodeDecodeError:
        rep.err("manifest 不是 UTF-8 文本")
        return {}
    out = {}
    for no, line in enumerate(text.splitlines(), 1):
        s = line.strip()
        if not s or s.startswith("#") or s.startswith(";"):
            continue
        if "=" not in s:
            rep.warn(f"manifest 第 {no} 行无法解析（缺少 =）: {s[:60]}")
            continue
        k, v = s.split("=", 1)
        k, v = k.strip(), v.strip()
        if len(v) >= 2 and v[0] == v[-1] and v[0] in "\"'":
            v = v[1:-1]
        if k in out:
            rep.err(f"manifest 字段重复: {k}")
        out[k] = v
    return out


def ver_tuple(v: str):
    m = re.match(r"^(\d+(?:\.\d+)*)", v.strip())
    return tuple(int(x) for x in m.group(1).split(".")) if m else ()


def png_size(data: bytes):
    if len(data) < 33 or data[:8] != b"\x89PNG\r\n\x1a\n" or data[12:16] != b"IHDR":
        return None
    return struct.unpack(">II", data[16:24])


class Package:
    def __init__(self, path, rep: Report):
        self.tf = tarfile.open(path, "r:gz")
        self.members = {}
        for m in self.tf.getmembers():
            name = m.name.rstrip("/")
            while name.startswith("./"):
                name = name[2:]
            self.members[name] = m
        self.app_tf = None
        self.app_members = {}
        if "app.tgz" in self.members:
            try:
                if self.members["app.tgz"].size > 256 * 1024 * 1024:
                    rep.err("app.tgz 超过 256MB，拒绝整包读入内存")
                    return
                f = self.tf.extractfile(self.members["app.tgz"])
                raw = f.read() if f else b""
                self.app_tf = tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz")
                self.app_members = {}
                for m in self.app_tf.getmembers():
                    name = m.name.rstrip("/")
                    while name.startswith("./"):
                        name = name[2:]
                    self.app_members[name] = m
            except Exception as e:  # noqa: BLE001
                rep.err(f"app.tgz 不是有效 tar.gz: {e}")

    def has(self, name):
        return name in self.members or name in self.app_members

    def read(self, name, limit=4_000_000):
        for tf, members in ((self.app_tf, self.app_members), (self.tf, self.members)):
            if tf and name in members:
                f = tf.extractfile(members[name])
                return f.read(limit) if f else b""
        return None

    def is_app_path(self, name):
        return name in self.app_members


def check_manifest(rep: Report, mf: dict):
    for k in REQUIRED_MANIFEST:
        if not mf.get(k, "").strip():
            rep.err(f"manifest 缺少必填字段: {k}")
    for k in RECOMMENDED_MANIFEST:
        if not mf.get(k, "").strip():
            rep.warn(f"manifest 建议填写字段: {k}")
    name = mf.get("appname", "")
    if name and not re.match(r"^[A-Za-z0-9][A-Za-z0-9._-]*$", name):
        rep.err(f"appname 含非法字符: {name!r}")
    if mf.get("platform") not in {"x86", "arm", "all"}:
        rep.err(f"platform 必须是 x86/arm/all，实际: {mf.get('platform')!r}")
    if mf.get("source") != "thirdparty":
        rep.warn(f"source 通常为 thirdparty，实际: {mf.get('source')!r}")
    if mf.get("install_type", "") not in {"", "root"}:
        rep.err(f"install_type 只能是空或 root，实际: {mf.get('install_type')!r}")
    if mf.get("install_type") == "root":
        rep.warn("install_type=root：安装到系统分区，确认确有必要")
    for k in BOOL_KEYS:
        if k in mf and mf[k].strip().lower() not in {"true", "false"}:
            rep.err(f"{k} 必须是 true/false，实际: {mf[k]!r}")
    sp = mf.get("service_port", "").strip()
    if sp:
        parts = [x.strip() for x in sp.split(",") if x.strip()]
        for part in parts:
            if not (part.isdigit() or re.match(r"^\$\{wizard_[A-Za-z0-9_]+\}$", part)):
                rep.err(f"service_port 段非法: {part!r}（端口或 ${{wizard_x}}）")
        if (len(parts) > 1 or "${" in sp) and ver_tuple(mf.get("os_min_version", "")) < (1, 2, 1200):
            rep.err("多端口/向导端口变量要求 os_min_version >= 1.2.1200")
    if name and mf.get("desktop_applaunchname") and "." not in mf["desktop_applaunchname"]:
        rep.warn("desktop_applaunchname 建议使用 <appname>.<entry> 形式")


def check_privilege(rep: Report, raw):
    if raw is None:
        rep.err("缺少 config/privilege")
        return
    try:
        d = json.loads(raw.decode("utf-8-sig"))
    except Exception as e:  # noqa: BLE001
        rep.err(f"config/privilege 不是合法 JSON: {e}")
        return
    run_as = (d.get("defaults") or {}).get("run-as", "package")
    if run_as not in {"package", "root"}:
        rep.err(f"privilege.run-as 必须是 package/root，实际: {run_as!r}")
    if run_as == "root":
        rep.warn("privilege.run-as=root：仅限生命周期特权动作，服务应降权运行")
    for k in ("username", "groupname"):
        if k in d and not re.match(r"^[A-Za-z_][A-Za-z0-9_-]*$", str(d[k])):
            rep.err(f"privilege.{k} 非法: {d[k]!r}")
    jg = d.get("join-groups")
    if jg is not None:
        if not isinstance(jg, list) or not all(isinstance(x, str) for x in jg):
            rep.err("privilege.join-groups 必须是字符串数组")
        elif "root" in jg:
            rep.err("privilege.join-groups 不应包含 root")


def check_resource(rep: Report, raw):
    if raw is None:
        rep.err("缺少 config/resource")
        return
    try:
        d = json.loads(raw.decode("utf-8-sig"))
    except Exception as e:  # noqa: BLE001
        rep.err(f"config/resource 不是合法 JSON: {e}")
        return
    if not isinstance(d, dict):
        rep.err("config/resource 顶层必须是对象")
        return
    for scope in d.get("api-scope", []) or []:
        if scope not in SCOPES:
            rep.warn(f"未识别的 api-scope: {scope!r}（常见: {', '.join(sorted(SCOPES))}；新 scope 属正常）")
    shares = (d.get("data-share") or {}).get("shares")
    if shares is not None:
        if not isinstance(shares, list):
            rep.err("data-share.shares 必须是数组")
        else:
            for sh in shares:
                nm = str((sh or {}).get("name", ""))
                if not nm or nm.startswith("/") or ".." in nm:
                    rep.err(f"data-share.shares[].name 非法: {nm!r}")
    linker = d.get("usr-local-linker") or {}
    for key in ("bin", "lib", "etc"):
        for item in linker.get(key, []) or []:
            if str(item).startswith("/") or ".." in str(item):
                rep.err(f"usr-local-linker.{key} 必须是应用内相对路径: {item!r}")
    for proj in (d.get("docker-project") or {}).get("projects", []) or []:
        path = str((proj or {}).get("path", ""))
        if not path or path.startswith("/") or ".." in path:
            rep.err(f"docker-project.projects[].path 非法: {path!r}")


def check_entry(rep: Report, pkg: Package, mf: dict):
    uidir = (mf.get("desktop_uidir") or "ui").strip().strip("/")
    cfg = pkg.read(f"{uidir}/config") or pkg.read(f"app/{uidir}/config")
    if cfg is None:
        has_ui = any(k == uidir or k.startswith(uidir + "/")
                     for k in list(pkg.members) + list(pkg.app_members))
        if has_ui:
            rep.err(f"缺少入口配置 {uidir}/config（在 app/ 或 app.tgz 内）")
        else:
            rep.warn(f"无 {uidir}/config：按无 UI 服务应用处理（fnpack --without-ui）；如需桌面入口请补")
        return
    try:
        d = json.loads(cfg.decode("utf-8-sig"))
    except Exception as e:  # noqa: BLE001
        rep.err(f"{uidir}/config 不是合法 JSON: {e}")
        return
    urls = (d or {}).get(".url")
    if not isinstance(urls, dict) or not urls:
        rep.err(f"{uidir}/config 缺少非空 .url 对象")
        return
    appname = mf.get("appname", "")
    for eid, ent in urls.items():
        if not isinstance(ent, dict):
            rep.err(f"入口 {eid} 必须是对象")
            continue
        if not ent.get("title"):
            rep.err(f"入口 {eid} 缺少 title")
        if ent.get("type") not in ENTRY_TYPES:
            rep.err(f"入口 {eid} type 必须是 iframe/url，实际: {ent.get('type')!r}")
        gp, gs = ent.get("gatewayPrefix"), ent.get("gatewaySocket")
        if bool(gp) != bool(gs):
            rep.err(f"入口 {eid} 的 gatewayPrefix/gatewaySocket 必须同时提供")
        if gp:
            if not str(gp).startswith(f"/app/{appname}"):
                rep.err(f"入口 {eid} gatewayPrefix 应以 /app/{appname} 开头: {gp!r}")
            if "/" in str(gs) or not str(gs).endswith(".sock"):
                rep.err(f"入口 {eid} gatewaySocket 只能是 .sock 文件名: {gs!r}")
        if ent.get("type") == "iframe" and not (ent.get("url") or gp or (ent.get("protocol") and ent.get("port"))):
            rep.err(f"入口 {eid} 是 iframe 但无 url/gatewayPrefix，也无 protocol+port")
        if ent.get("type") == "url" and not ent.get("url"):
            rep.err(f"入口 {eid} 是 url 但缺少 url")
        icon = ent.get("icon")
        if icon:
            rel = str(icon).replace("{0}", "64")
            if not (pkg.is_app_path(f"{uidir}/{rel}") or pkg.has(f"app/{uidir}/{rel}")):
                rep.warn(f"入口 {eid} 图标不存在: {uidir}/{rel}")
    launch = mf.get("desktop_applaunchname")
    if launch and launch not in urls:
        rep.err(f"desktop_applaunchname={launch!r} 不在 {uidir}/config 的 .url 中")


def check_icons(rep: Report, pkg: Package):
    for name, want in (("ICON.PNG", 64), ("ICON_256.PNG", 256)):
        raw = pkg.read(name)
        if raw is None:
            rep.err(f"缺少 {name}")
            continue
        if len(raw) > 1024 * 1024:
            rep.err(f"{name} 超过 1024KB: {len(raw)}B")
        size = png_size(raw)
        if not size and not (raw[:2] == b"\xff\xd8" and len(raw) >= 256 and raw[-2:] == b"\xff\xd9"):
            rep.err(f"{name} 不是有效 PNG/JPG 图片")
        elif not size:
            rep.info(f"{name} 为 JPG（文档允许），未校验尺寸")
        elif size != (want, want):
            rep.warn(f"{name} 文档建议 {want}x{want}，实际 {size[0]}x{size[1]}（已发布包常见 512）")


def check_cmd(rep: Report, pkg: Package):
    for s in CMD_SCRIPTS:
        m = pkg.members.get(f"cmd/{s}")
        if m is None:
            rep.err(f"缺少生命周期脚本 cmd/{s}")
            continue
        if m.size == 0:
            rep.err(f"cmd/{s} 为空文件")
        if not (m.mode & 0o111):
            rep.warn(f"cmd/{s} 没有可执行位（mode={oct(m.mode & 0o777)}）")
    if "cmd/main" not in pkg.members and "cmd" not in pkg.members:
        rep.err("缺少 cmd/ 目录")


def check_wizard(rep: Report, pkg: Package):
    seen = {}
    any_file = False
    for kind in ("install", "upgrade", "uninstall", "config"):
        raw = pkg.read(f"wizard/{kind}")
        if raw is None:
            continue
        any_file = True
        try:
            steps = json.loads(raw.decode("utf-8-sig"))
        except Exception as e:  # noqa: BLE001
            rep.err(f"wizard/{kind} 不是合法 JSON: {e}")
            continue
        if not isinstance(steps, list):
            rep.err(f"wizard/{kind} 顶层必须是数组")
            continue
        for si, step in enumerate(steps):
            items = (step or {}).get("items")
            if not isinstance(items, list) or not items:
                rep.err(f"wizard/{kind} 第 {si+1} 步缺少 items")
                continue
            for it in items:
                field = str((it or {}).get("field", ""))
                typ = (it or {}).get("type")
                if not field and typ != "tips":
                    rep.err(f"wizard/{kind} 第 {si+1} 步有 item 缺少 field")
                    continue
                if typ == "tips":
                    continue
                if field.startswith("TRIM_"):
                    rep.err(f"wizard 字段不得使用 TRIM_ 前缀: {field}")
                if typ not in WIZARD_TYPES:
                    rep.err(f"wizard 字段 {field} type 非法: {typ!r}")
                if field in seen and seen[field] == kind:
                    rep.err(f"wizard/{kind} 字段 {field} 重复")
                seen[field] = kind
                rules = (it or {}).get("rules") or []
                for rule in (rules if isinstance(rules, list) else [rules]):
                    if not isinstance(rule, dict):
                        rep.err(f"wizard 字段 {field} rules 项必须是对象")
                    elif "required" in rule and not isinstance(rule["required"], bool):
                        rep.err(f"wizard 字段 {field} rules.required 必须是布尔值")
    if not any_file:
        rep.warn("wizard/ 下没有 install/upgrade/uninstall/config 表单项（目录应存在）")


def check_meta(rep: Report, pkg: Package):
    has_sum = pkg.has("META-INF/checksums.json")
    has_sig = pkg.has("META-INF/signature.json")
    has_crt = pkg.has("META-INF/developer.crt")
    if not has_sig:
        rep.warn("缺少 META-INF/signature.json：未签名包，只能本地调试，不能上架")
    if has_sig and not has_crt:
        rep.err("有 signature.json 但缺少 META-INF/developer.crt")
    if not has_sum:
        rep.warn("缺少 META-INF/checksums.json")
        return
    try:
        d = json.loads(pkg.read("META-INF/checksums.json").decode("utf-8-sig"))
    except Exception as e:  # noqa: BLE001
        rep.err(f"checksums.json 不是合法 JSON: {e}")
        return
    files = (d or {}).get("files") or []
    listed = {f.get("path") for f in files if isinstance(f, dict)}
    for f in files:
        if not isinstance(f, dict) or not f.get("path"):
            continue
        path = f["path"]
        m = pkg.members.get(path)
        if m is None:
            rep.err(f"checksums 列出的文件不存在: {path}")
            continue
        h = hashlib.sha256()
        fh = pkg.tf.extractfile(m)
        while True:
            chunk = fh.read(1 << 20)
            if not chunk:
                break
            h.update(chunk)
        if f.get("sha256") and h.hexdigest() != f["sha256"]:
            rep.err(f"checksums 不匹配: {path}")
    for must in ("manifest", "cmd/main"):
        if must not in listed:
            rep.warn(f"checksums 未覆盖 {must}")


def read_outer(pkg: Package, name):
    if name in pkg.members:
        f = pkg.tf.extractfile(pkg.members[name])
        return f.read() if f else b""
    return None


def check_one(path: str):
    rep = Report(path)
    try:
        pkg = Package(path, rep)
    except Exception as e:  # noqa: BLE001
        rep.err(f"无法读取 FPK（需要 tar.gz）: {e}")
        return rep, {}
    try:
        for need in ("manifest", "ICON.PNG", "ICON_256.PNG", "cmd/main",
                     "config/privilege", "config/resource"):
            if not pkg.has(need):
                rep.err(f"缺少必需文件: {need}")
        if not pkg.has("app.tgz") and not any(k == "app" or k.startswith("app/") for k in pkg.members):
            rep.err("缺少应用负载 app/ 或 app.tgz")
        if not any(k == "wizard" or k.startswith("wizard/") for k in pkg.members):
            rep.warn("缺少 wizard/ 目录（fnpack 打包要求该目录存在）")
        mf = {}
        raw = pkg.read("manifest")
        if raw is not None:
            mf = parse_manifest(raw, rep)
            check_manifest(rep, mf)
        check_privilege(rep, read_outer(pkg, "config/privilege"))
        check_resource(rep, read_outer(pkg, "config/resource"))
        if mf:
            check_entry(rep, pkg, mf)
        check_icons(rep, pkg)
        check_cmd(rep, pkg)
        check_wizard(rep, pkg)
        check_meta(rep, pkg)
    finally:
        pkg.tf.close()
        if pkg.app_tf:
            pkg.app_tf.close()
    return rep, mf


def main(argv=None):
    ap = argparse.ArgumentParser(description="FPK 只读预检（不安装、不联网）")
    ap.add_argument("fpk", nargs="+", help="一个或多个 .fpk 文件")
    ap.add_argument("--json", action="store_true", help="输出 JSON")
    args = ap.parse_args(argv)
    results, failed = [], False
    for path in args.fpk:
        rep, mf = check_one(path)
        failed = failed or not rep.ok
        results.append({
            "fpk": path, "ok": rep.ok,
            "appname": mf.get("appname"), "version": mf.get("version"),
            "platform": mf.get("platform"),
            "errors": rep.errors, "warnings": rep.warnings, "infos": rep.infos,
        })
        if not args.json:
            tag = "PASS" if rep.ok else "FAIL"
            print(f"[{tag}] {path}  ({len(rep.errors)} errors, {len(rep.warnings)} warnings)")
            for m in rep.errors:
                print(f"  E {m}")
            for m in rep.warnings:
                print(f"  W {m}")
            for m in rep.infos:
                print(f"  I {m}")
            if mf:
                print(f"  app={mf.get('appname')} version={mf.get('version')} platform={mf.get('platform')}")
    if args.json:
        print(json.dumps(results, ensure_ascii=False, indent=2))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
