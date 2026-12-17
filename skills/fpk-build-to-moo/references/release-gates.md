# 发布门禁：脱敏 / 代码审计 / CI / E2E

> 顺序固定：**范围冻结 → 脱敏 → 独立代码审计 → CI → 本地 E2E → 真机 E2E → 发布**。
> 任何一步失败都回到对应步骤；变更集一变，后面的门禁全部重跑。**不得自审自批**。

## 0. 范围冻结
- 先列本轮允许改的文件（绝对路径/清单），`git diff --stat` 与清单逐项对账；出现范围外文件 = FAIL。
- 记录回滚点：上一版 commit / tag / FPK / 数据备份路径。
- 禁止 `git add -A`；提交用显式文件清单。

## 0.5 构建门（0.6.667 起，发布构建唯一入口）
- **必须** `bash build_release.sh [all|x86|arm]`；它内部设 `MOO_RELEASE=1`，先要求工作树全净，构建后复核
  `go version -m`：不得出现 `+dirty`、`vcs.modified` 必须为 false、`vcs.revision` 必须等于 HEAD；**缺 vcs 戳（如 `-buildvcs=false`）同样视为失败**。
- 先用 `bash build_release.sh --check` 预检（不构建）；不干净就**先提交**（含 `internal/api/changelog_current.json`、
  `internal/reco/snapshots.json`、`internal/api/default_blacklist.json` 等生成物），再构建。
- **禁止**把 `bash build.sh all`（不带 `MOO_RELEASE=1`）当作发布构建——0.6.666 就是这样产出了
  `v0.6.653-...+dirty` 的二进制（17:29 构建，20:10 才提交），事后无法从 tag 复现。
- `build.sh` 已收紧：`MOO_RELEASE=1` 在非 git 目录直接失败；发布模式构建改动工作树或产出 `+dirty` 一律 error。

## 1. 脱敏门（0 命中才放行）
- 扫描对象：`SKILL.md`、`README.md`、`INSTALL.md`、`references/`、`templates/`、`scripts/` 以及要发布的 release 正文/索引。
- 模式至少覆盖：真实内网 IPv4、内网域名、账号/仓库名、个人邮箱、GitHub token 前缀（ghp / github_pat / gho / ghs，各自后接下划线）/ API key（sk- 前缀）、私钥块、`password/token/secret/api_key` 赋值、私有工作区路径、未发布构件的 64-hex 哈希。
- 允许：RFC5737 `192.0.2.x`、`example.com`、`127.0.0.1`、占位符 `<...>`；**真实 `moo.json` 里的可访问地址是例外，但不得把它贴进公开文档**。
- 本技能：`python3 skills/ci_check.py`（内含同源模式；从仓库根执行，根目录含 `skills/`、`tools/`、`docs/`）。
- 命中即修后重扫；不得用 `# sanitize:ignore` 掩盖真实值。

## 2. 独立代码审计门
由**独立子 agent/审计人**执行，主会话不代审。检查清单：
- **范围**：只改清单内文件；无调试残留（probe 脚本、`console.log`、`kbDebug`、临时开关、TODO/FIXME 入库）。
- **凭据/地址**：无硬编码口令、token、私钥、内网 IP/域名、个人邮箱；示例用占位符。
- **鉴权/加密**：新增/修改的鉴权、签名、验签、token 传递逐条复核；不得为调试放宽鉴权。
- **数据**：卸载/升级/迁移的删除边界；是否只删自己的目录；失败是否可回滚。
- **发布**：资产矩阵、`.sha256`/`.minisig`、tag、索引顺序、同版本规则。
- **文档**：命令与真实工具一致（`fnpack 1.2.4`、`appcenter-cli install-fpk --env`）；链接/锚点可达；无过期断言。
- 输出 `AUDIT_<date>.md`，结论只能是 **APPROVED / REJECTED**，附证据（命令输出/文件行号）。变更集一变必须重审。

## 3. CI 门
### M 技能（moo 仓内）
- `.github/workflows/skills-check.yml` → `python3 skills/ci_check.py`
- `ci_check.py` 已覆盖：frontmatter、链接、安装器 dry-run、各技能 unittest、**E2E local**、敏感模式扫描。
- 修改 `ci_check.py` 或新增技能测试后，必须本地跑一遍 `python3 skills/ci_check.py`。
- 当前本地结果：单测全绿；E2E PASS；sanitize 由 `ci_check.py` 覆盖；`git diff --check` 0（数量以实际输出为准，不写死）。

## 4. E2E 门
### 4.1 本地 E2E（每次 CI 必跑）
`python3 tests/e2e_local.py`：
1. 有 `fnpack` 时真实 `fnpack build -d` 产出 FPK；没有时用合成 FPK 兜底（CI 无 fnpack 也能跑）。
2. 校验 `manifest.checksum == md5(app.tgz)`、`app.tgz` 无外层 `app/` 前缀、根图标 ≥512。
3. 生成 `moo.json` + `fnpack.json`，本地 HTTP 服务后回读索引/FPK/图标，核对 sha256/size/字段。
4. 全程临时目录，不写设备、不联网。

### 4.2 真机 E2E（可选，仅一次性测试设备）
见 [../tests/e2e_device.md](../tests/e2e_device.md)。红线：
- 只在**可丢弃的测试设备**跑；不碰生产机/测试机上的全量生产版。
- 应用名用 `e2e-` 前缀；先备份 `@appdata`、快照数据指纹；跑完清理自己创建的测试应用/源。
- 不把真实口令/IP 写进脚本；凭据运行时注入。
- 至少覆盖：首装（含 `--env`）、配置改端口、卸载保留/删除数据、升级四步、失败路径、商店添加源/安装/更新。

## 5. 发布门
- **已发布向导字段兼容门（0.6.682 撤包事故，永久）**：改了 `fnos/wizard/*` 字段名/type 或安装回调的版本，必须跑「旧版已装（`app_env` 仍存旧字段值）→ 用真实平台 `update/task` 升级到新包」验证，并保留新字段 `wizard_download_dir_pick` + 旧 `wizard_download_dir` 兼容读取；**只测全新安装不算过门**（0.680–682 把 `wizard_download_dir` 从 text 改 file，旧值 `downloads` 被平台以 `Code 10000: file wizard_download_dir must be an absolute path` 拒绝，所有老安装「更新胶囊」永久失败）。
- 用户验收 + 明确推送口令；**推送是独立动作**，前置门禁通过 ≠ 授权推送。
- **打 tag 前必须先等 GitHub main 的 Gate 绿**（2026-11-05 事故：commit 推上去立刻打 tag，Gate 随即在 tag 上判红）：
  `python3 tools/wait_ci_green.py --expect-sha <即将打 tag 的 GitHub sha>`
  退出码 0 才允许 `git tag` / API 建 tag；1=红、2=超时、3=tag 目标 ≠ main，一律停。
- **tag 必须指向 GitHub main HEAD**：GitHub 与 Gitea 是两套提交历史（sha 不同），不能用本地/Gitea 的 HEAD 当 GitHub tag 目标；用 `--expect-sha` 拿 GitHub main sha 校验。
- 自更新应用：每架构 `FPK + .sha256 + .minisig`；资产矩阵、tag、索引顺序、兜底三 URL、asset digest 全过。
- **索引跟版提交与 tag 同一次推送**（tag 打在含索引的提交上）；只推 tag 后补索引会让 `Verify release assets` 判红，补完须把 tag 移到含索引提交并确认新 run 绿。清单见 [self-update-signing.md](self-update-signing.md) §7。
- 发布后回读：`/api/about` 版本、bundle 指纹、数据零回归、icon 尺寸、release 资产 sha。
- **`releases/latest` 指针 + 药丸可见性（2026-11-08 事故，不可省）**：Moo 与 Moo Mate 的 release 同放 `Blue-Mink/moo` 一个仓，`/releases/latest` **全仓只有一个指针**。
  1. 转正 PATCH 必须带 `{"make_latest":"true"}`（moo）/ `{"make_latest":"false"}`（mate）。不带就沿用上一任指针——**0.6.539 发了等于没发**。
  2. `GET /repos/Blue-Mink/moo/releases/latest` 的 `tag_name` 必须 == `v<本次版本>`，不等即发布失败。
  3. **药丸验收（站旧版视角）**：`MOO_SELFUPDATE_AS_VERSION=<上一版>` 起独立实例 → `GET /api/store-update` 必须 `has_update:true` + `available_version=<新版>`；或对真在旧版的机器只读 `?force=1`。
  4. 客户端必须校验 tag 形态：`mate-v0.2.55` 这类非版本号不得当作「最新版本」，否则静默判无更新且短路整条兜底（详见 `AGENTS.md`「GitHub `releases/latest` 指针铁律」与 `MOO_PILL_LATEST_TODO.md`）。

## 6. 证据记录
| 门 | 命令/产出 | 结果 |
|---|---|---|
| 范围 | `git diff --stat` + 清单 | 待填 |
| 脱敏 | `tests/sanitize.py` / `skills/ci_check.py` | 待填 |
| 审计 | `AUDIT_<date>.md` | 待填 |
| CI | workflow / `tests/ci.sh` | 待填 |
| E2E | `tests/e2e_local.py` + 真机记录 | 待填 |
| 发布 | release 资产/索引回读 | 待填 |
