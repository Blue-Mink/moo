<p align="center">
  <img src="docs/readme-logo.png" width="92" alt="Moo logo" /><br/>
</p>

<h1 align="center">For fnOS<br/>Moo is more</h1>

<p align="center">
  在飞牛 NAS 上装一个第三方应用中心，聚合应用浏览 / 安装 / 更新 / 下载，通知推送开箱即用
</p>

<p align="center">
  <a href="https://github.com/Blue-Mink/moo/releases/latest"><img alt="FPK" src="https://img.shields.io/badge/FPK-0.6.689-2563eb?style=flat-square"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-single_binary-00add8?style=flat-square&logo=go&logoColor=white">
  <img alt="Platform" src="https://img.shields.io/badge/fnOS-x86__64_%7C_arm64-7c3aed?style=flat-square">
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/License-MIT-111827?style=flat-square"></a>
</p>

<p align="center">
  <a href="https://github.com/Blue-Mink/moo/releases/latest">下载 FPK</a> ·
  <a href="https://moo.285098.xyz">Moo 官网</a> ·
  <a href="https://dev.285098.xyz">云函数状态页</a> ·
  <a href="应用介绍.md">应用介绍（图文）</a> ·
  <a href="https://github.com/Blue-Mink/moo/releases">更新日志</a> ·
  <a href="https://github.com/conversun/fnos-apps">fnos-apps（上游）</a> ·
  <a href="https://github.com/Blue-Mink/moo/issues">反馈问题</a>
</p>

本仓库包含 Moo 的全部源码：Go 后端（单二进制，web embed）+ React / TypeScript 前端（Vite 构建后内嵌），发布产物为 x86_64 / arm64 双架构 FPK（0.6.303 起）。应用目录数据来自三大平台——飞牛官方应用中心、FnDepot、fnos-apps（conversun），Moo 只负责聚合、归类与推送，不修改上游数据。仓库根部的 `moo.json` 是自索引——**本仓库本身就是一个 Moo 应用源**（见下方「作为 Moo 应用源」）。

<p align="center">
  <img src="docs/readme-mobile-1.png" width="100%" alt="移动端（暗黑模式）：主页 / 系统设置 / 加速源 / 发现"/><br/>
  <b>移动端 · 主页 / 系统设置 / 加速源 / 发现（暗黑模式）</b><br/>
  App Store 风格列表 · 搜索可直接贴源链接 · 收藏与关注源
</p>

<p align="center">
  <img src="docs/readme-mobile-2.png" width="86%" alt="移动端设置：备份 / 通知 / 关于"/><br/>
  <b>移动端 · 设置（备份 / 通知 / 关于）</b><br/>
  设置备份与缓存清理 · 外部渠道推送 · 关于与更新日志
</p>

<p align="center">
  <img src="docs/readme-pc-home.png" width="100%" alt="桌面端主页"/><br/>
  <b>桌面端 · 主页</b><br/>
  18 个领域分类 chip · 应用网格 · 批量操作与拖拽排序
</p>

<table>
  <tr>
    <td width="50%" align="center"><img src="docs/readme-pc-detail.png" width="98%" alt="应用详情" /></td>
    <td width="50%" align="center"><img src="docs/readme-pc-settings.png" width="98%" alt="设置" /></td>
  </tr>
  <tr>
    <td align="center"><b>应用详情</b></td>
    <td align="center"><b>设置</b></td>
  </tr>
</table>

## 安装

| # | 做什么 | 说明 |
| --- | --- | --- |
| 1 | [下载 FPK](https://github.com/Blue-Mink/moo/releases/latest) | 当前 `0.6.689` · x86 `985480c60ff7991d1bbd01f5035fa432a1661658c498c8f8feb051a2dbd3a69f`（5.66MB） / arm `cadf6eb37b5bc92cf828e4c1d63c61f0fd46f343cb427944d85672f55de32163`（5.18MB） |
| 2 | 应用中心 → 手动安装 | 向导可选 Web 端口（默认 `38100`） |
| 3 | 面板打开 `/app/moo/` | 统一网关入口，继承面板登录 + 仅管理员 |
| 4 | （可选）配置推送渠道 | 设置 → 通知设置：企业微信 / 钉钉 / 飞书等 7 种外部渠道 |

运行要求：fnOS x86_64 / arm64。无其他依赖——后端 Go 单二进制（web embed），前端构建后内嵌，整包约 5.3 MB（x86）/ 4.8 MB（arm）。

> [!TIP]
> 装完可应用内自更新：版本号红点 + 确认框，走平台升级通道就地更新，`@appdata` 数据保留。

## 作为 Moo 应用源

仓库根部的 `moo.json` 是按 [Moo 应用源协议](docs/Moo应用源协议.md) 生成的自索引（当前收录最近 2 个版本，下载链接指向本仓库 releases，含 SHA256）。在 Moo 中添加本仓库作为源：

- 搜索框直接粘贴 `https://github.com/Blue-Mink/moo` → 自动识别为源
- 或 设置 → 应用源 → 添加源：仓库地址 / raw 直链（`…/raw/main/moo.json`）均可

这也是协议的最小可用示例源；字段规范、多版本与 `packages` 结构、版本比较规则见 [docs/Moo应用源协议.md](docs/Moo应用源协议.md)。
想把自己的仓库也做成这样的源？用 [`tools/update_moo_json.py`](tools/update_moo_json.py) 一条命令维护（见 [维护指南](templates/MOO_JSON_MAINTENANCE.md)，可配 [发版自动更新](templates/moo-autoupdate.yml)）。

仓库根部的 `changelog.md` / `docs.md` / `devdocs.md` 是「关于」页的远程清单（更新日志 / 文档与技能 / 开发者文档）：改文件即生效，不需要发版。

## 为什么这样设计

| 能力 | 说明 |
| --- | --- |
| 三源同步 | 飞牛官方应用中心 · FnDepot（V1/V2）· fnos-apps；内置官方精选源清单（一键同步官源清单 / 清理旧清单 / 恢复），去重 / 重命名 / 拖拽排序 |
| 智能归类 | 18 个领域分类：精选表优先 → 标签映射 → 关键词兜底，官方口径对齐 |
| 通知体系 | 30+ 事件 × 7 外部渠道，内容三档 × 形式按渠道可选；应用内通知恒开、永不漏记 |
| GitHub 加速 | 多镜像测速自动优选，自更新 / FPK 下载 / 源同步全链路走加速；全挂告警 + 恢复通知 |
| 应用内自更新 | 平台升级通道就地更新，`@appdata` 数据保留；版本号红点 + 确认框 |
| 收藏与关注 | 应用收藏、关注源（新增应用推送 + 关注源报表）、忽略更新（列表可找回） |
| 搜索贴源 | 搜索框直接粘贴 GitHub / FnDepot 源地址，自动识别源并搜索其应用 |
| 深链现场恢复 | 详情/设置页（含所选 tab）写入 URL，外链返回与 F5 刷新同帧恢复现场、无跳闪（0.6.282） |
| 直链源韧性 | GitHub 系 `.json` 直链源自动展开镜像与 jsDelivr 兜底候选、兜底独立超时；同步失败通知附原因（0.6.283） |
| 网页端三视图 | 极简 / 极光 / 标准三种浏览模式：极光色板 12 组三段渐变按应用稳定取色，详情与设置对话框底板同风格，宽屏一行四卡（0.6.284→298） |
| 平台架构 | 详情页显示源提供的全部架构（x86 / arm），安装按本机架构自动选包（arm 设备选 arm 包）；发布双架构 FPK（0.6.303） |
| 分类胶囊冻结 | 桌面端分类胶囊行移入顶栏 sticky 冻结区，长列表滚动时分类常显可点（0.6.305） |
| 毛玻璃胶囊风格 | 全页按钮/徽章（安装/打开/更新/下载 FPK/保存等）统一磨砂浅蓝胶囊语言；详情/设置对话框玻璃化（半透明底+背景虚化）+45% 遮罩景深；页面环境光背景（0.6.306→308） |
| 关于页更新日志 | 设置 → 关于 tab 以卡片展示最新更新日志（0.6.311 起跟随最新版本：当前构建内嵌发布说明与源条目取版本号更大者；README 同款渲染、卡内滚动；0.6.326 起逐条分行、超过 5 条分页） |
| 应用去重三档 | 发现页分类行一键切换「全部 / 标准合并 / 只留官方」；同名应用按「已装 → 官方目录 → 本机可装」优先保留，官方源有条目即显示官方（0.6.312→313） |
| 内存与复制 | 后台刷新内存占用优化；修复应用源链接复制（0.6.314） |
| 源列表自动同步 | 设置 → 应用源一键同步内置官源清单（只增不删）/ 清理旧默认清单 / 恢复；同地址自动去重、同名自动消歧（0.6.316→318） |
| 桌面鼠标习惯 | 网页端一键切换「单击 / 双击」打开应用详情，偏好本地记忆（0.6.319） |
| 系统空间应用 | 修复系统空间（root）应用升级被「无法确定存储卷」误拦；补齐官方系统应用与应用中心安装应用的图标（0.6.320） |
| 安装向导增强 | 向导多选项字段渲染为单选组（默认项预选）、开关字段渲染为真开关，未知类型回落文本框（0.6.321） |
| 安装位置遵循设置 | FPK 安装 / 升级遵循「应用安装位置」设置（含多卷机器），安装位置下拉标注 `/volN` 挂载路径（0.6.325） |
| 加速源智能优选 | Docker 镜像组「智能」模式自动测速优选最快镜像，失败诚实报错（0.6.325） |
| 安全加固 | 源列表同步对清单中的非公网地址默认跳过（可显式放开）；镜像健康端点改为管理员权限（0.6.325） |
| 应用溯源 | 详情页显示应用的上游来源，并可「添加上游源 / 禁用 fork 源 / 禁用应用」；整仓 fork 式搬运按 fork parent 判定上游（0.6.326） |
| 强制上游策略 | 更新策略新增第四档：搬运来源的应用自动更新为上游原作者版本，与原三档并存（0.6.326） |
| 禁用应用 | 被禁用的应用从列表 / 搜索 / 推荐中隐藏，发现页「禁用列表」可一键找回（0.6.326） |
| 版本比较统一 | 修复版本号带数字修订号（如 `1.13.0-1`）检测不到更新的问题，全产品统一为唯一比较器，杜绝更新徽章误判（0.6.330） |
| 日志页单行排版 | 日志改为「时间｜级别｜详情」单行、行尾展开/收起，去右侧滚动条、内容铺满（0.6.344） |
| 下载并行安装排队 | 多任务下载并行（峰值 3）、安装严格排队（带位次提示），不再互相阻塞（0.6.347） |
| 真实运行状态 | 列表显示应用真实运行状态，停用应用置灰「启动」、点击即启动（0.6.348） |
| 官方源 OAuth 端口 | 官方源 OAuth 授权登录适配自定义面板端口，改端口无需重启；脚本同步镜像仓按内容指纹识别归上游（0.6.349→351） |
| 备份与缓存 | 配置快照一键备份 / 周期自动备份；已下载 FPK 缓存自动清理 |
| 下载中心 | aria2 高速下载 + 断点续传，任务状态全透明、可暂停 / 删除 |
| 近期 UI 打磨 | 详情页动作列竖排、卡面与详情页 ⋯ 菜单同源（含「下载 / 安装本地包」）、设置页与分类行间距收拢、日志页展开按钮位置固定、详情页状态文案与 `</br>` 描述显示修复（0.6.358→369）；发现页图标下名称居中（0.6.373） |
| 自更新韧性 | 自更新探测与下载多通道兜底（官方 API / release 页 / 自索引 moo.json / FnDepot / 加速镜像），每条通道同时取 FPK + SHA256 + minisign 签名，缺一即拒绝（fail-closed）（0.6.370→371） |
| 图片完整性 | 预览图与 README 内嵌图校验声明长度与文件尾部标记，截断 / 残缺不入缓存并重抓，坏缓存自动忽略（0.6.372→374） |
| 移动端行列表 | 右侧「收藏 / 主操作 / 更多」三个按钮等宽统一 28px、列间距 14px、触控热区 40×40，行高不足时不被压扁（0.6.375→376） |
| 落盘与抓图日志 | 图标缓存后台落盘消除并发竞态；抓图日志区分「请求取消 / 超时 / 真截断」，不再把取消误记为截断（0.6.377） |
| 发现页推荐位 | 推荐位改读远程清单（一行一条 `appname@源名`），顺序与条数随清单调整、改清单免重建 FPK，缺应用整条跳过不留空位；横幅按条数自适应；移动端 Dock 与列表同宽、搜索展开不再折行（0.6.378→380） |
| 加速源与图片兜底 | 新增 GH TBAP GitHub 加速源（实测最快，抖动时自动换源）；README 图片 / 预览图 404 需两个独立来源都失联才判死，误判负缓存由 30 分钟缩短到 5 分钟（0.6.381→383） |
| 远端清单与加速源 | 应用源 / 推荐位 / GitHub·Docker 加速源 / KSpeeder 清单统一改读 `lists/`，设置页可「同步 / 恢复」，改清单免重建 FPK；加速源改为 GitHub / Docker / 科学加速三个子 tab，智能选源与加速开关独立、列表直接选源、自定义多地址，分批测速不互相抢带宽（0.6.512→528） |
| 设置页收纳 | 已下载 FPK / 源列表 / 日志 / 加速监测 / 排序 / 通知总开关整行可点折叠；FPK 支持上传与批量删除；应用源删除改批量选择、「恢复源」改「刷新源」；更新策略新增「自动（推荐）」，手动策略收进折叠；关于页显示实时内存（0.6.529→535） |
| 推荐位配色 | 发现页推荐位卡片配色可由远程清单行尾指定（`aurora-1`…`aurora-12` 或裸数字），未指定时沿用哈希配色（0.6.536） |
| 授权与通知 | 官方源授权新增「新标签页授权」（局域网 http 下也能完成，面板地址自动取当前访问地址）；关于页更新日志铺满卡片；企业微信卡片去掉顶部重复来源行，标题与时间顶到首行（0.6.537→539） |
| 自动更新与依赖 | 「依赖被占用」可设三档（跳过 / 提示 / 自动停用），自动停用只在指定时段与白名单内动手；依赖方停用改由服务端事务保证，升级成功、失败或进程中断都会自动恢复启动（0.6.547→552） |
| 升级向导与时段校验 | 官方应用升级前先预检缺必填项 / 许可协议 / 依赖占用，社区源升级缺必填项直接弹向导填完继续；自动停用时段写错（相同或不足 1 小时）当场红字拦住保存，合法时显示总时长并标注跨零点（0.6.540→551） |
| 稳定性 | 需人工确认向导的应用 12 小时内不再重试（同版本换新包自动重新探测）；连点「更新」不再重复提交；分片加载失败可一键重试、不再白屏；修复依赖方停不掉 / 网络失败 / 关窗后一直停着不恢复（0.6.540→552） |
| 界面细节 | 详情页「安装位置」只显示 `vol1` / `vol2`；关于页更新日志与详情页说明框的底色与卡片一致（详情页保留圆角描边）（0.6.550→552） |
| 恢复与对账 | 操作状态落盘，重启后仍能看到上次安装 / 更新 / 卸载的结果（中断的标「重启中断」）；页面断线自动续传，续不上按操作 ID 轮询；自更新重启后自动对账，未生效 / 未知会提示（0.6.553→566） |
| 提示与下架 | 异常与「需手动处理」提示收敛到「有更新」页；新增需手动处理清单，12 分钟超时的应用 6 小时内不再反复重试；下架名单强制验签 + 按包指纹拦截，命中保留卡片标「已下架」，手机行列表角标移到右上角（0.6.553→566） |
| 下载与稳定性 | 429 限流感知与线路归因、同 host 不重复撞、加速源 19→14；断线漏结算改幂等、「应用中心正忙」自动退避、黑名单误判修正（0.6.553→566） |
| 源自动停用与自愈 | 失效源改为「连续失败才停」，停用后按低频探测自愈（30 天内最多自动恢复 2 次，超限只提示手动开启）；空源与索引解析失败不误停；判定结果与时间可在源列表查看（`last_verdict` / `verdict_at`）（0.6.567→579） |
| 源同步与测速可见 | 源列表同步每轮出摘要（新增源立即刷新目录、失败地址 6→24 小时退避）；加速源测速每轮一行摘要、降频与下次时间可见，「立即测速」即点即测、连点只跑一轮（0.6.567→579） |
| 去重 · 官方源 · 通知 · 数据目录 | 去重档位三档改两档（代表卡优先真实项目源，搬运卡不因版本更高顶掉上游），大小写同名只提示不合并；官方源会话原子写 + 可选加密、授权范围可选「仅应用中心」；企微超长正文按 4096 字节截断，新增源停用 / 恢复 / 自愈上限 / 加密未生效四类通知；数据目录归属校验与写入守卫（`/api/datadir-health`）（0.6.567→579） |

## 工作原理

```mermaid
flowchart LR
    A["应用中心安装 FPK"] --> B["wizard 选 Web 端口<br/>默认 38100"]
    B --> C["moo-server 仅监听回环<br/>唯一入口：面板网关 /app/moo/"]
    C --> D["三源同步 + 内置官源清单<br/>18 类智能归类"]
    D --> E["更新监测 + GitHub 加速<br/>镜像测速自动优选"]
    E --> F["30+ 事件 × 7 渠道<br/>内容三档推送"]
```

**一句话总结**：后端只监听回环地址，面板网关是唯一入口——继承面板登录态、仅管理员可见，不额外暴露任何公网端口。

## 通知体系

- **事件**：应用生命周期（安装 / 更新 / 卸载 / 下载 × 成功失败）、应用更新摘要、关注源变化、加速源切换 / 全挂、自身健康与资源告警、备份完成……共 30+ 类，逐条开关 + 手动触发
- **渠道**：企业微信（卡片 / 富文本表格 / 经典 markdown）· 钉钉 · 飞书 · Server酱 · PushPlus · Bark · 通用 Webhook
- **内容**：简洁（关键信息）/ 友好（关键摘要 + 折叠）/ 完整（全部信息），渠道测试即发欢迎语

## 端口与入口

| 项 | 值 | 说明 |
| --- | --- | --- |
| Web 端口 | `38100`（向导可改） | 后端仅监听回环，不直接对外 |
| 面板入口 | `/app/moo/` | 唯一入口，走面板统一网关 |

> [!NOTE]
> 入口继承面板登录 + 仅管理员，因此跨设备访问需先有面板的远程访问（如 FN Connect）。

## 仓库结构

```
cmd/          daemon 入口
cmd/moo-mate/ Moo Mate 伴侣工具（独立二进制、独立 FPK、独立发布线 mate-v*）
internal/     后端：目录构建 / 源管理 / 通知 / 加速 / 自更新 / API
frontend/     前端：React + TypeScript（Vite）
fnos/         FPK manifest 与生命周期脚本
fnos-mate/    Moo Mate 的 FPK manifest 与生命周期脚本
build-mate.sh Moo Mate 打包脚本（x86 / arm）
docs/         文档（API / 应用源协议 / 设计记录）与 README 配图
tools/        辅助工具：索引生成（Go/Python）、索引一键维护、邀请新源
templates/    给第三方源作者的模板：维护指南 / GitHub Actions 工作流
skills/       Agent Skills：使用与诊断（moo/）、构建并发布到 Moo（fpk-build-to-moo/）、应用内 AI 资料包（ai/）、第三方应用安全审核（moo-app-security-audit/）
```

## 从源码构建

```bash
./build.sh x86    # 产出 moo_<version>_x86.fpk（首次自动下载 fnpack）
./build.sh arm    # arm 版（交叉编译 + manifest platform=arm）
./build.sh all    # 双架构一次出
go test ./...     # 单元测试
```

## 文档与技能

| 资源 | 说明 | 下载 |
|---|---|---|
| [应用介绍（图文）](应用介绍.md) | 面向用户的完整图文手册：逐页功能讲解（Dock 五键 / 七 tab 设置 / 详情 / 向导）+ moo.json 源协议 + FAQ，全部截图为应用内真实界面 | [zip](downloads/moo-doc-intro.zip) |
| [社区应用规范](docs/COMMUNITY-APP-STANDARDS.md) | 收录底线与红线清单（P1~P12）、权限与隐私、内容与言论要求、上架门槛、下架与申诉流程；争议案件按此处置 | [md](docs/COMMUNITY-APP-STANDARDS.md) |
| [API 文档](docs/API.md) | 全部 HTTP 端点、请求/响应字段、SSE 事件、鉴权与错误码 | [zip](downloads/moo-doc-api.zip) |
| [应用源协议](docs/Moo应用源协议.md) | `moo.json` 完整规范：字段全表、18 项固定分类、多版本与 `packages`、版本比较规则、7 份带注释示例、FAQ | [zip](downloads/moo-doc-protocol.zip) |
| [邀请新源工具](tools/moo_invite.py) | 邀请上游作者把项目做成 Moo 应用源：`--repo OWNER/REPO` 一条命令搞定——自动读 Release 与包内 `manifest`（appname / 版本 / 架构 / sha256 / 字节数 / 图标 / README 全部自动），产出可直接提交的 `moo.json`、**一键新建预填链接**（新建时作者点开 → Commit 即完成，无需 fork/PR；已有 `moo.json` 则只补版本节点）、邀请 issue 正文与一键开 issue 脚本；Release 不在 GitHub 时用 `--fpk-url` 手工模式 | — |
| [仓库手册 AGENTS.md](docs/AGENTS.md) | 面向在仓库内工作的 Agent 与维护者：项目速览与目录地图、构建与提交前本地门、部署到 fnOS 的四铁律与回滚、发布顺序、脱敏硬规则、反复踩过的坑 | [zip](downloads/moo-doc-agents.zip) |
| [使用与诊断技能](skills/moo/) | Agent Skill：四平面核心模型、完整 API 镜像、安装与热替换、安全规则、排障 | [zip](downloads/moo-skill-usage.zip) |
| [应用内 AI 资料包](skills/ai/) | 资料型技能：Moo 应用内 AI 助手的行为约定（纪律十条 / 排障四段式 / 去重报告版 / 静态安全扫描），按 `manifest.json` 逐文件哈希同步进应用 | [zip](downloads/moo-skill-ai.zip) |
| [应用安全审核技能](skills/moo-app-security-audit/) | Agent Skill：第三方 FPK 安全体检——病毒/木马/恶意脚本、数据破坏与勒索、权限面、弱默认口令、攻击面；三层分析（元数据 → 源码 → 解包二进制），附 `fpk_audit.py` | [zip](downloads/moo-skill-security-audit.zip) |
| [Moo 自身安全审核报告（v0.6.329）](SECURITY-AUDIT-0.6.329.md) | 用上表的安全审核技能对 **Moo 自身**做三层审核（元数据 → 源码 → 解包二进制）：八维安全分 68 🟡、M1–M6 恶意面全未命中、minisign + sha256 双验签通过、发现清单（1 中 2 低 3 信息）与完整复现步骤 | — |

> 其余三项随本仓库分发（见 [`skills/`](skills/)），「下载」列为对应资源的单独压缩包（保持原目录结构）。

📦 **[下载「文档与技能」压缩包](downloads/moo-docs-skills.zip)**（约 175 KB）——内容严格对应 Moo 关于页「文档和技能」卡片：`README.md`、`应用介绍.md`、`docs/API.md` 与两个 Agent Skill（`skills/moo`、`skills/moo-app-security-audit`），解压后把 `skills/` 下的目录放进工作区即可被 Agent 识别；配图不打包，见仓库 [`docs/`](docs/)。开发者向的构建 / 发布 / 索引维护材料另见 **[开发者文档压缩包](downloads/moo-devdocs.zip)**。

## 开发者须知

想把项目做成 fnOS 应用（FPK）并上架：先读 **[社区应用规范](docs/COMMUNITY-APP-STANDARDS.md)**（收录门槛、红线与处置流程），再构建与本地验证，然后发布到 Moo / FnDepot，最后用脚本让 `moo.json` 跟着每次发版自动更新。

| 资源 | 说明 | 下载 |
|---|---|---|
| [FPK 构建技能](https://github.com/Blue-Mink/fn-fpk-builder-skill) | Agent Skill：FPK 打包 / 校验 / 发布 / SSH 部署与排障 | [main.zip](https://github.com/Blue-Mink/fn-fpk-builder-skill/archive/refs/heads/main.zip) |
| [构建并发布到 Moo 技能](skills/fpk-build-to-moo/) | Agent Skill：**从构建 FPK 到发布 Moo 的全流程**——构建与本地验证 → 写 `moo.json` → 放仓库（匿名可达）→ 搜索框自测 → 添加为源与详情页验收 → 版本迭代与发布脱敏 | [zip](downloads/moo-skill-build-export.zip) |
| [发布到 FnDepot 技能](https://github.com/Blue-Mink/fpk-build-to-fndepot-skill) | Agent Skill：FnDepot V2 协议与上架流程 | [main.zip](https://github.com/Blue-Mink/fpk-build-to-fndepot-skill/archive/refs/heads/main.zip) |
| [索引维护脚本](tools/update_moo_json.py) | 已有 `moo.json` 的仓库只更新一个应用：读包内 manifest 自动算 sha256 与字节、按 Release 约定拼直链、加/更新 `releases` 节点（默认只留最近 2 版，`--keep 0` 全留），**其余应用逐字节不变**；`--check` 供 CI 复算；默认拒绝把索引写回更旧版本（要补录旧版才加 `--allow-downgrade`）；`--sync-meta` 可选按 manifest 同步显示名 / 简介 / 许可证等字段。附 [维护指南](templates/MOO_JSON_MAINTENANCE.md) 与 [发版自动更新工作流](templates/moo-autoupdate.yml)（预发布不进索引、下载后与 `asset.digest` 逐包对账） | — |
| [开发者文档下载包](downloads/moo-devdocs.zip) | 本节的离线合集：FPK 构建技能、发布到 Moo 技能、索引维护说明与脚本、自动跟版工作流模板（约 352 KB） | [zip](downloads/moo-devdocs.zip) |

> `fn-fpk-builder` / `fpk-build-to-fndepot` 为独立仓库的技能，克隆到工作区的 `skills/` 目录即可被 Agent 识别（「下载」列为 GitHub 自动归档）；`skills/fpk-build-to-moo` 随本仓库分发。

## 相关项目：Moo Mate（伴侣工具）

Moo 的伴侣工具：粘贴第三方 GitHub 仓库链接，自动发现其中的飞牛应用并生成 moo.json 索引，本机托管、一键加源到 Moo（无需上传 GitHub）；支持仓库目录形态、图标自动补齐、应用日志与数据备份 / 恢复，GitHub Token 自动复用 Moo 的设置。

安装（任选其一）：

- **Moo 商店**：Moo 里添加源 `https://raw.githubusercontent.com/Blue-Mink/moo/main/moo.json`，搜「Moo Mate」安装
- **FnDepot 源**：添加源 `https://raw.githubusercontent.com/Blue-Mink/FnDepot/main/fnpack.json`，在列表中找到 Moo Mate
- **手动**：下载 `moo-mate_0.2.80_x86.fpk`（或 `_arm.fpk`），校验同名 `.sha256` 后在应用中心手动安装

用法三步：粘贴仓库链接 → 确认发现的应用并生成索引 → 一键加源到本机 Moo。

| 项 | 值 |
| --- | --- |
| 端口 | `38108`（仅本机回环，经面板网关访问） |
| 平台 | x86 / arm |
| 自更新 | 应用内自更新：从 GitHub 拉取新包，sha256 与 minisign 双校验通过后交系统应用中心就地升级，缺侧车或验签不过即拒绝；升级不丢数据 |
| GitHub Token | 自动复用本机 Moo 的设置，伴侣侧无需填写 |

功能与使用细节见 [cmd/moo-mate/README.md](cmd/moo-mate/README.md)。

## 📄 许可证

[MIT License](LICENSE) · © 2026–2027 Blue-Mink

---

## 🙏 致谢

- [conversun/fnos-apps](https://github.com/conversun/fnos-apps) —— 第三方应用目录数据源，Moo 由其发展而来
- [FnDepot](https://github.com/EWEDLCM/FnDepot) 及其源开发者们 —— 第三方应用源生态
- [fn-knock](https://github.com/kci-lnk/fn-knock-turborepo) —— 通知事件中心与设置备份的形式参考、发布审计（CI 门禁）借鉴
- [飞牛 fnOS](https://www.fnnas.com/) —— 友好的 NAS 操作系统
- [@SwrodKing](https://github.com/SwrodKing) —— 早期开发者，多项体验改进与加速源能力源自他的提交
- [@Went0706](https://github.com/Went0706) —— 反馈 Moo Mate 同步流量过高问题并给出完整抓包与源码定位，促成流量修复
- 所有早期参与 Moo 开发、测试与反馈的贡献者 —— 感谢你们为 Moo 打下的基础
- AI 模型 —— 开发全程协作伙伴

---

<div align="center">

**如果觉得好用，顺手点个 ⭐ Star 支持一下！**

Made with ❤️ by [Blue-Mink](https://github.com/Blue-Mink)

</div>
