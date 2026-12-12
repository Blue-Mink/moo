# 安装：fnos-app-dev（跨 Agent）

飞牛 fnOS 应用开发与设备验收的桥接技能：包规范、统一网关/开放 API、fnpack 构建签名、FPK 只读预检。
纯 Markdown + Python 3 标准库，无第三方依赖、不联网。

## 一键安装

```bash
S=<本技能目录>/scripts/install.sh
sh $S --list
sh $S --target claude-code --apply        # ~/.claude/skills/
sh $S --target codex --apply              # ~/.codex/prompts/
sh $S --target cursor --apply             # .cursor/rules/
sh $S --target agents-md --apply          # AGENTS.md
sh $S --target skills-dir --dest <目录> --apply
```

| 参数 | 说明 |
|---|---|
| `--target` | `qwenpaw` `claude-code` `qwen-code` `agents-skills` `skills-dir` / `codex` `gemini-cli` `hermes` `generic` / `agents-md` `cursor` `windsurf` `cline` `copilot` `kiro` / `all-project` |
| `--dest` | 自定义目录（`skills-dir`/`hermes`/`generic` 必填） |
| `--link` | 软链代替复制 |
| `--apply` | 真正写入（默认 dry-run） |

## 依赖

| 依赖 | 用途 | 缺失时 |
|---|---|---|
| `python3` ≥ 3.8 | `scripts/fpk_preflight.py` 只读预检 | 预检不可用，其余文档仍可读 |
| `fnpack` | 建包、签名、`cert status` | 无法构建/签名（官方下载） |
| `fnos-cli` 技能（可选） | 设备安装、状态、入口验收 | 跳过设备侧步骤，按文档用 `appcenter-cli` |

## 预检

```bash
python3 scripts/fpk_preflight.py myapp.fpk           # PASS/FAIL + 警告
python3 scripts/fpk_preflight.py myapp.fpk --json    # 机器可读
```

只读：不修改 FPK、不安装、不联网。退出码 0=无错误，1=有错误。

## 自检与卸载

```bash
sh scripts/install.sh --target skills-dir --dest /tmp/skills-test   # dry-run
python3 scripts/fpk_preflight.py --help 2>/dev/null || true
```

卸载：删落地目录；规则/提示词文件按 `begin/end` 段落或整文件删除。

## Windows（PowerShell 5.1+）

```powershell
powershell -ExecutionPolicy Bypass -File scripts\install.ps1 -List
powershell -ExecutionPolicy Bypass -File scripts\install.ps1 -Target claude-code -Apply
powershell -ExecutionPolicy Bypass -File scripts\install.ps1 -Target skills-dir -Dest D:\skills -Apply
```

参数与 `install.sh` 一致：`-Target` `-Dest` `-Dep` `-Link` `-Apply` `-List`；默认 dry-run。
