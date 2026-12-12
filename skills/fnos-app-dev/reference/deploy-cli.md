# 部署与验收（fnos-cli 0.7.0）

## 1. 环境

```bash
CLI=/path/to/skills/fnos-cli/scripts/fnos-cli
XDG_CACHE_HOME="$HOME/.cache" $CLI --version
```

若启动器因 `HOME` 为符号链接而拒绝默认缓存目录，显式设置 `XDG_CACHE_HOME`（见 fnos-cli 的本地说明）。

登录按 fnos-cli SKILL：`login --authorize-only --agent-name '<name>'` → 用户浏览器授权 → `login --code '<code>'`。未登录前不要执行写操作。

## 2. 安装前预检（必做）

```bash
# 本地包：上传+解析+约束检查，不安装
$CLI app install-fpk myapp.fpk --volume-id 1 --dry-run --yes

# NAS 上已有包：必须是具体 /vol.../*.fpk，≤10GB
$CLI app install-fpk --remote-path /vol1/1000/myapp.fpk --volume-id 1 --dry-run --yes
```

预检输出 JSON 计划：appname、version、packageType、卷、是否要求许可/向导。**计划不符就不要正式安装。**

## 3. 正式安装

```bash
# 普通包
$CLI app install-fpk myapp.fpk --volume-id 1 --yes

# 带向导参数 / API scope（按包实际需要）
$CLI app install-fpk myapp.fpk --volume-id 1 \
  --custom-parameters '[{"key":"port","value":8080}]' \
  --api-scope '{"trim.file.userAccess":true}' --yes

# 许可 + 失败自动取消
$CLI app install-fpk myapp.fpk --volume-id 1 --accept-license --cancel-on-failure --yes
```

- `--volume-id` 不传则用应用中心 `downloadAndInstallVolumeID`；没有可用默认卷会拒绝。
- 默认安装后启动；需要保持停止用 `--no-start`。
- `--custom-parameters` 对应应用中心 `customParameters`；`--api-scope` 对应 `systemParameters.apiScope`——**这是安装期注入，不能替代包内 `config/resource` 的 `api-scope` 声明**；两者不一致时以实测为准并记录。
- 卸载：`app uninstall <app> --yes`，CLI 会等待应用从已安装列表消失。

## 4. 失败处理

| 现象 | 含义 | 动作 |
|---|---|---|
| `20001` | 所选存储卷不可用 | 查卷存在/挂载/健康，换卷；勿重试同卷 |
| `10500` | 应用中心不支持该启动/停止状态操作 | `app status` 看状态；必要时用应用中心界面 |
| 需要许可但缺 `--accept-license` | CLI 拒绝自动决策 | 用户审阅许可后显式加 |
| 需要自定义向导但缺 `--custom-parameters` | CLI 拒绝猜参数 | 按 `wizard/*` 收集后传 JSON |
| 需要自定义卸载向导 | CLI 拒绝自动卸载 | 走应用中心界面或先取得用户决策 |
| 依赖应用需变更 / Docker 不可用 / OS 不匹配 | CLI 拒绝 | 先处理依赖/环境 |
| 安装/更新失败 | stderr 含 taskId、app、version、卷、状态、后端 message | 按上下文定位，不要盲重试 |
| 上传/解析失败 | 包结构、签名、manifest 或卷问题 | 先跑 `fpk_preflight.py` 与 `--dry-run` |

## 5. 安装后验收（按序，缺一不算通过）

1. **登记正确**：`app status <app>` 的 appname/version/卷 与预期一致。
2. **入口可用**：`app entry list`（必要时 `--only-hidden`）能看到本次入口；`app desktop list` 证实入口/图标已上桌面。
3. **运行时正确**：进程在跑、`TRIM_SERVICE_PORT` 端口监听、网关路径 `/app/{appname}/` 返回预期。
4. **配置生效**：`app config detail <app>`、`app config wizard <app>` 反映向导值；需要时 `app config auth-paths`。
5. **无错误**：应用日志与系统日志无新增 ERROR/panic；启动脚本没有「进程在但服务未就绪」。
6. **升级不丢数据**：升级/重启后 `var` 数据与用户配置保持；抽样比对关键记录数。
7. **卸载可回滚**：确认包内 `uninstall_*` 行为符合预期；卸载后登记消失、残留目录符合设计。

## 6. 纪律

- 同一包连续失败 3 次：停止重试，保留 stderr/日志，回到预检与包结构。
- 不用 `raw` 调未知端点；`raw` 只对审计过的只读端点免 `--yes`。
- 不把 `--yes` 当默认；写操作明确目标应用与卷。
- 生产设备只做只读核对；安装/升级/卸载前确认授权与备份。

## 3.5 官方 appcenter-cli（设备本机）

fnos-cli 是远端运维通道；设备本机也可用官方 CLI（安装于设备，非本工作区）：

```bash
appcenter-cli install-fpk myapp.fpk [--env config.env]   # 向导参数走环境变量文件
appcenter-cli install-local                              # 项目已在设备上：本地打包+安装
appcenter-cli default-volume                             # 查看默认安装卷
appcenter-cli default-volume 1                           # 设置默认安装卷
appcenter-cli list / start <app> / stop <app>            # 列表/启停（版本不同命令集略有差异；无 upgrade 子命令）
```

- `config.env` 里是向导字段同名变量（如 `wizard_app_port=8080`）；含账号/密码/token 的文件不得入库。
- 手动安装（应用中心界面）会联网校验签名，可能出现三类提示：未经验证（`--nosign`）、校验失败（证书无效/注销/归属不符）、无法校验（网络/校验服务不可达）；`appcenter-cli` 无此交互。
- 入口打不开先查三处：`app/ui/config` 的 `gatewayPrefix` 与 `url` 应为 `/app/{appname}`、`gatewaySocket=app.sock`；`cmd/main` 应监听 `${TRIM_APPDEST}/app.sock`；`app/www/index.html` 存在。
