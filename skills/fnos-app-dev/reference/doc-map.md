# 文档地图（36 页）

- 在线索引：<https://developer.fnnas.com/llms.txt>（AI 索引）；全量：`llms-full.txt`
- 完整性：`llms.txt`=36、`llms-full.txt` 的 `Source:`=36、站点 `/docs/`+`/api/` 抓链接=36，三方一致（2026-12-13 复查）
- 页面顶部「复制给 AI」可复制当前页 Markdown；给 AI 的提问模板见 `/docs/ai-guide`
- 本地原文（仅本地存档，不随技能分发）：`fnnas-docs/pages/`（36 个文件，`docs__*.md` 开发文档 + `api__*.md` 开放 API；标题↔文件见 `fnnas-docs/_index.txt` / `_order.txt`，导航顺序）
- 全站摘要：本地 `fnnas-docs/DIGEST.md`；对照分析：本地 `fnnas-docs/ANALYSIS_DOCS_VS_CLI.md`（均不随技能分发）

刷新方式：重抓 `llms.txt` 得到新页表 → 逐页取 `.md`（同 `_index.txt` 格式）。

## 页面清单

| # | 页面 | 路径 |
|---|---|---|
| 00 | 欢迎加入 | /docs/guide/index.md |
| 01 | AI 辅助开发 | /docs/ai-guide/index.md |
| 02 | 常见问题 | /docs/faq/index.md |
| 03 | 更新日志 | /docs/update-log/index.md |
| 04 | 准备工作 | /docs/quick-started/prerequisites/index.md |
| 05 | 创建应用 | /docs/quick-started/create-application/index.md |
| 06 | 测试应用 | /docs/quick-started/test-application/index.md |
| 07 | 应用签名 | /docs/quick-started/app-signing/index.md |
| 08 | 上架应用 | /docs/quick-started/publish-application/index.md |
| 09 | 应用框架 | /docs/core-concepts/framework/index.md |
| 10 | Manifest | /docs/core-concepts/manifest/index.md |
| 11 | 环境变量 | /docs/core-concepts/environment-variables/index.md |
| 12 | 应用权限 | /docs/core-concepts/privilege/index.md |
| 13 | 应用资源 | /docs/core-concepts/resource/index.md |
| 14 | 应用入口 | /docs/core-concepts/app-entry/index.md |
| 15 | 统一网关 | /docs/core-concepts/gateway-registration/index.md |
| 16 | 用户向导 | /docs/core-concepts/wizard/index.md |
| 17 | 应用依赖 | /docs/core-concepts/dependency/index.md |
| 18 | 中间件服务 | /docs/core-concepts/middleware/index.md |
| 19 | 运行时环境 | /docs/core-concepts/runtime/index.md |
| 20 | 图标 | /docs/core-concepts/icon/index.md |
| 21 | Native 应用案例 | /docs/examples/native/index.md |
| 22 | Docker 应用案例 | /docs/examples/docker/index.md |
| 23 | appcenter-cli | /docs/cli/appcentercli/index.md |
| 24 | fnpack | /docs/cli/fnpack/index.md |
| 25 | 概述 | /api/overview/index.md |
| 26 | 调用方式 | /api/calling/index.md |
| 27 | 平台配置 | /api/platform-config/index.md |
| 28 | 授权与文件概览 | /api/authorization/overview/index.md |
| 29 | 应用共享授权路径 | /api/authorization/shared-access/index.md |
| 30 | 用户个人授权路径 | /api/authorization/user-access/index.md |
| 31 | 文件权限检查 | /api/authorization/file-acl/index.md |
| 32 | 路径转换 | /api/authorization/path-convert/index.md |
| 33 | 页面路由 | /api/page/routing/index.md |
| 34 | 页面交互 | /api/page/ui/index.md |
| 35 | 错误码 | /api/error-codes/index.md |

## 分组导航

1. **入门**：欢迎、AI 辅助开发、FAQ、更新日志（版本变更先看这里）
2. **快速开始**：准备 → 创建 → 测试 → 签名 → 上架（按序）
3. **核心概念**：框架/Manifest/环境变量/权限/资源/入口/网关/向导/依赖/中间件/运行时/图标（写包必读）
4. **案例**：Native（Node+React）、Docker（nginx）——结构与本地联调范式
5. **CLI**：fnpack（构建签名）、appcenter-cli（设备安装）
6. **开放 API**：概述/调用/配置/授权/ACL/路径/路由/交互/错误码（写接口必读）
