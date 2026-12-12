---
name: fnos-app-dev
description: "飞牛 fnOS 应用开发与设备验收的桥接技能：按官方开发文档核对 manifest、权限、资源、入口、统一网关与开放 API，用 fnpack 构建和签名，用 fnos-cli 预检、安装并验收 FPK。用户要开发/打包/签名/上架 fnOS 应用，或要把 FPK 装到设备上验证时使用。商店发布走 fpk-build-to-moo / fn-fpk-builder；纯设备运维走 fnos-cli。"
---

# fnOS 应用开发 × fnos-cli

本技能把「官方开发文档（包内规范）」和「fnos-cli 技能（设备操作）」拼成一条可验收的流水线。**不复制两份上游文档的全文**，只给跨层决策、命令组合和验收口径。

## 先读哪一页

| 任务 | 读 |
|---|---|
| 写 manifest / 权限 / 资源 / 入口 / 向导 / 图标 | [规范速查](reference/spec.md) |
| 统一网关、开放 API、JS SDK、错误码 | [接口速查](reference/openapi.md) |
| fnpack 建包、签名、上架流程 | [构建与发布](reference/build-sign-publish.md) |
| 装到设备、预检、验收、排障 | [部署与验收](reference/deploy-cli.md) |
| 36 页文档地图 / 本地存档位置 | [文档地图](reference/doc-map.md) |

设备登录、文件、Docker、日志等纯运维能力，安装并阅读 `fnos-cli` 技能的 `SKILL.md`；本技能不重复。

## 三条硬规则

1. **文档管包内，fnos-cli 管包外**：manifest/目录结构/网关/API 以官方文档为准；安装、状态、入口列表、任务以 fnos-cli 实测为准。两者冲突时先核对版本门槛，再以设备实测为准并记录差异。
2. **先预检再安装**：本地 FPK 一律先 `app install-fpk ... --dry-run --yes`，确认解析计划、卷、向导/许可要求后再正式安装；不要拿「能装上」代替「规范正确」。
3. **签名与 root 是上架红线**：`--nosign` 只用于本地调试；长期 root 服务不予上架。fnos-cli 能安装不等于能过审。

## 标准流水线

```bash
# 0) 规范自检（只读，不安装）
python3 skills/fnos-app-dev/scripts/fpk_preflight.py myapp.fpk

# 1) 构建（正式包必须带开发者证书）
cd myapp && fnpack build            # 本地调试：fnpack build --nosign

# 2) 设备预检（上传解析 + 约束检查，不安装）
XDG_CACHE_HOME="$HOME/.cache" \
  /path/to/skills/fnos-cli/scripts/fnos-cli app install-fpk myapp.fpk --volume-id 1 --dry-run --yes

# 3) 正式安装
... app install-fpk myapp.fpk --volume-id 1 --yes

# 4) 验收
... app status myapp
... app entry list
... app desktop list
```

## 常见错配（按症状查）

| 症状 | 先查 | 处理 |
|---|---|---|
| 安装报 `20001` | `--volume-id` 对应卷是否存在/挂载/健康 | 换健康卷，勿反复重试 |
| 启停报 `10500` | `app status` 与包内 `ctl_stop`/`cmd/main status` | 用应用中心界面或修正状态脚本 |
| 装了但桌面无图标 | `app/ui/config` 的入口 ID 与 `desktop_applaunchname`；`app entry list` | 改包重装，勿手改运行态 |
| 网关 404 / 502 | `gatewayPrefix`、`gatewaySocket` 是否在 target 下、服务是否监听 | 用 `/app/{appname}` 实测，查应用日志 |
| 应用内授权失败 | `api-scope` 是否声明、`micro_app=true`、是否在宿主环境 | 对照 `reference/openapi.md` 与错误码 |
| 需要自定义卸载向导 | fnos-cli 会拒绝自动卸载 | 走应用中心界面，或先收集用户决策 |
| 上架被拒「签名不一致」 | 证书归属、是否 `--nosign`、包是否打包后又被改 | 重新签名打包，不要改包内文件 |

## 边界

- 不改上游 `skills/fnos-cli`；本技能只做桥接与预检。上游升级时整目录替换，不影响这里。
- 预检脚本只读：不修改 FPK、不安装、不联网。
- 商店索引/发布（moo.json、fnpack.json、三端推送）不在本技能范围，走 `fpk-build-to-moo` 或 `fn-fpk-builder`。
