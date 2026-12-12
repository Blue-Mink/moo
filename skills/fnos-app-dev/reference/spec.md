# 包规范速查（官方文档压缩版）

来源：developer.fnnas.com 开发文档（2026-12-03）。字段名逐字保留，取值以文档为准。

## 1. 包根目录

| 路径 | 必需 | 说明 |
|---|---|---|
| `manifest` | 是 | 无扩展名，`key=value` 或 `key = value` |
| `ICON.PNG` | 是 | 64×64，PNG/JPG，sRGB，≤1024KB，圆角矩形风格 |
| `ICON_256.PNG` | 是 | 256×256，同上 |
| `app/` | 是 | 运行文件；`app/ui/` 为入口与图标 |
| `cmd/` | 是 | 生命周期脚本 |
| `config/privilege` | 是 | 合法 JSON |
| `config/resource` | 是 | 合法 JSON |
| `wizard/` | 是 | 目录必须存在；4 个表单文件可选 |
| `META-INF/` | 构建生成 | `signature.json`、`checksums.json`、`developer.crt` |

安装后 `/var/apps/{appname}`：`target`→`/volN/@appcenter/{appname}`、`etc`→`@appconf`、`var`→`@appdata`、`tmp`→`@apptemp`、`home`→`@apphome`、`shares/`（resource 声明）。

## 2. manifest

| 字段 | 取值 / 说明 |
|---|---|
| `appname` | 唯一标识 |
| `version` | 如 `1.0.0`、`2.1.3-beta` |
| `display_name` / `desc` | 展示名 / 描述（desc 可含 HTML） |
| `source` | 第三方应用填 `thirdparty` |
| `platform` | `x86`（默认）/ `arm` / `all`；`all` 表示同时支持两种架构，**不改变包内容**：原生包须两架构产物/依赖都兼容并分别验证，Docker 包须镜像支持 `linux/amd64` 与 `linux/arm64`；体积敏感时建议分别打 x86/arm 包 |
| `maintainer` / `maintainer_url` | 开发者 / 开发者网站或联系方式 |
| `distributor` / `distributor_url` | 发布者（可与开发者不同）/ 发布者网站或联系方式 |
| `os_min_version` / `os_max_version` | 按实测填写，不虚报 |
| `ctl_stop` | `true` 显示启动/停止/状态；`false` 隐藏 |
| `install_type` | 空=用户选卷；`root`=系统分区 |
| `install_dep_apps` | 多依赖 `:` 分隔；最低版本 `database>2.2.2` |
| `desktop_uidir` | 默认 `ui`，相对应用目录 |
| `desktop_applaunchname` | 应用卡片打开的入口 ID，必须存在于 `{uidir}/config` |
| `service_port` | 可省略；1.2.1200+ 支持逗号多端口与 `${wizard_x}` 变量 |
| `checkport` | 默认 `true`；启动前检查全部声明端口，任一占用即拒绝启动 |
| `disable_authorization_path` | `true` 隐藏授权目录设置（仅在不需要用户选路径时） |
| `changelog` | 更新说明，面向用户、简洁 |
| `micro_app` | 调用前端 JS SDK 必须设 `true`；否则页面不按微应用加载，SDK 可能无法初始化 |

## 3. cmd 生命周期

`install_init/install_callback`、`main`（`start|stop|status`）、`upgrade_init/upgrade_callback`、`uninstall_init/uninstall_callback`、`config_init/config_callback`。

- 退出码：`0` 成功（status=运行中）；`1` 失败；status 未运行=`3`。
- 脚本应可重复执行；失败前把用户可读原因写入 `$TRIM_TEMP_LOGFILE` 再非零退出。
- 服务类应用：启动后要确认服务真正就绪，不能「进程已建」即返回成功。

## 4. 环境变量（只用变量，不硬编码路径）

- 应用：`TRIM_APPNAME`、`TRIM_APPVER`、`TRIM_OLD_APPVER`
- 路径：`TRIM_APPDEST`、`TRIM_PKGETC`、`TRIM_PKGVAR`、`TRIM_PKGTMP`、`TRIM_PKGHOME`、`TRIM_PKGMETA`、`TRIM_APPDEST_VOL`
- 应用状态：`TRIM_APP_STATUS` 取值 `INSTALL` / `START` / `UPGRADE` / `UNINSTALL` / `STOP` / `CONFIG`
- 用户：`TRIM_USERNAME`、`TRIM_GROUPNAME`、`TRIM_UID`、`TRIM_GID`（应用用户）；`TRIM_RUN_USERNAME`、`TRIM_RUN_GROUPNAME`、`TRIM_RUN_UID`、`TRIM_RUN_GID`（当前执行脚本者，特权操作时可能不同）
- 资源/网络：`TRIM_SERVICE_PORT`、`TRIM_DATA_SHARE_PATHS`（`:` 分隔）、`TRIM_DATA_ACCESSIBLE_PATHS`（`:` 分隔）；共享目录也可经 `/var/apps/{app}/share/...` 软链访问
- API：`TRIM_API_TOKEN`（调用开放 API 的 Bearer）
- 临时/日志：`TRIM_TEMP_LOGFILE`、`TRIM_TEMP_UPGRADE_FOLDER`、`TRIM_PKGINST_TEMP_DIR`、`TRIM_TEMP_TPKFILE`
- 系统：`TRIM_SYS_VERSION`、`TRIM_SYS_VERSION_MAJOR`、`TRIM_SYS_VERSION_MINOR`、`TRIM_SYS_VERSION_BUILD`、`TRIM_SYS_ARCH`、`TRIM_KERNEL_VERSION`、`TRIM_SYS_MACHINE_ID`、`TRIM_SYS_LANGUAGE`、`TRIM_SYS_TIMEZONE`（`Asia/Shanghai` 形式；1.2.1200+，Compose 可用 `${TRIM_SYS_TIMEZONE}`）
- 向导字段直接成为同名环境变量（**不要**加 `TRIM_` 前缀）。

## 5. config/privilege

```json
{ "defaults": { "run-as": "package" }, "username": "myapp", "groupname": "myapp", "join-groups": ["video","render"] }
```

- 默认 `run-as=package`（专用包用户）；username/groupname 省略时按 appname 生成。
- `join-groups` 只加确实需要的组（GPU：`video`/`render`），勿用 root 换硬件访问。
- `run-as=root` 仅限生命周期脚本特权动作；对外服务启动前 `runuser` 降权。长期 root 服务不予上架。

## 6. config/resource

```json
{
  "data-share": { "shares": [ { "name": "myapp/documents", "permission": { "rw": ["other_user"], "ro": [] } } ] },
  "usr-local-linker": { "bin": ["bin/myapp-cli"], "lib": [], "etc": [] },
  "docker-project": { "projects": [ { "name": "myapp-stack", "path": "docker" } ] },
  "api-scope": ["trim.file.userAccess","trim.file.userAcl"]
}
```

- `data-share`：安装时创建共享目录（Windows ACL），路径取 `TRIM_DATA_SHARE_PATHS` 或 `/var/apps/{app}/share/...`；`permission` 仅在他人需要访问时配置。
- `usr-local-linker`：bin→/usr/local/bin、lib→/usr/local/lib、etc→/usr/local/etc；命令名带应用标识，避免通用名。
- `docker-project.path` 相对 `app/`，目录内需有 `docker-compose.yaml`。
- `api-scope` 只声明实际使用的能力；见 `openapi.md`。

## 7. app/ui/config 入口

```json
{ ".url": { "myapp.main": {
  "title":"My App","icon":"images/icon_{0}.png","type":"iframe",
  "protocol":"","gatewayPrefix":"/app/myapp","gatewaySocket":"app.sock",
  "url":"/app/myapp","allUsers":true } } }
```

- `type`：`iframe`（桌面窗口内）/ `url`（浏览器页）。
- 网关入口只看 `gatewayPrefix`+`gatewaySocket`，`protocol`/`port` 被忽略；socket 只写文件名，必须在 target 下。
- 文件打开方式：`fileTypes:["txt","md"]`、`noDisplay:true`；系统会在 URL 后追加 `?path=...`；若同时在 `config/resource` 声明 `trim.file.userAccess`，用户从文件管理器经该入口打开文件时系统会自动完成该文件的个人授权。
- 入口 `port`/`url` 支持 `${wizard_port}`/`${wizard_path}`；`control.accessPerm`=`editable|readonly|hidden`。
- 多入口：ID 用 `appname.` 前缀；`desktop_applaunchname` 指定卡片入口；管理员入口用 `allUsers=false` + `control.accessPerm=readonly`。
- `feature.app`（App ≥1.36.0）：`navigationStyle`(default/custom)、`navigationBarTextStyle`(auto/black/white)、`navigationBarBackgroundColor`(auto/RRGGBB)、`statusBarStyle`(default/hidden)、`backgroundColor`、`pageOrientation`(auto/portrait/landscape)、`desktopMode`(auto/true/false)、`hideCopyLink`。

## 8. wizard/{install,upgrade,uninstall,config}

JSON 数组，元素 `{stepTitle, items:[...]}`；item 字段：`type`（text/password/radio/checkbox/select/switch/tips）、`field`（即环境变量名）、`label`、`initValue`、`options`、`rules`（required/min/max/len/pattern + message）、`helpText`。

- 自定义字段建议 `wizard_` 前缀；禁用 `TRIM_`；字段名一旦发布保持稳定。
- 只收集无法自动检测/默认的必需值；密码类用 `password`，不写日志。

## 9. 依赖 / 中间件 / 运行时

- `install_dep_apps=database:cache`：从右到左安装启用，**不递归**，直接依赖都要声明；最低版本 `database>2.2.2`。
- 中间件：`redis` / `minio` / `rabbitmq`，用独立 db/key/bucket/queue 命名空间。
- 运行时：`python312` / `nodejs_v22` / `java-21-openjdk`，调用前把 `/var/apps/<pkg>/target/bin` 加入 PATH。

## 10. 图标

包图标 64/256 两个文件；入口图标 `images/icon_{0}.png`（提供 `icon_64.png`、`icon_256.png`）。要求 PNG/JPG、sRGB、≤1024KB、完整正方形、圆角矩形主体、64px 仍清晰、不贴边。


## 11. 安装后目录与流程

```text
/var/apps/{appname}/
  target -> /volN/@appcenter/{appname}   # 应用文件
  etc    -> /volN/@appconf/{appname}
  var    -> /volN/@appdata/{appname}
  tmp    -> /volN/@apptemp/{appname}
  home   -> /volN/@apphome/{appname}
  meta / shares / cmd / wizard / manifest / ICON*.PNG
```

- 流程：`install_init → 解包 → install_callback`；升级与配置同理；升级时若应用在运行，系统可能先停后启。
- `status` 退出码：`0` 运行中、`3` 未运行；`1` 失败。`ctl_stop=false` 用于静态/配置型应用，隐藏启停。
- 脚本要可重复执行（安装/升级可能重跑）。

## 12. 案例要点（Native / Docker）

- Native（Notepad）：服务监听 `${TRIM_APPDEST}/app.sock`；本地开发用端口 + `PORT`/`SOCKET_PATH` 切换；前端用相对路径，`base=/app/notepad/`；从网关 Header `X-Trim-Userid` 取当前用户，取不到时回退本地标识。
- Docker（nginx）：`app/docker/docker-compose.yaml`，`ports: "${TRIM_SERVICE_PORT}:80"`，镜像目录挂 `${TRIM_APPDEST}/...`；`config/resource.docker-project.path=docker`；`cmd/main` 的 `start/stop` 可空操作，`status` 用 `docker inspect` 判运行；**`service_port` 必须是宿主机映射端口**，入口 `port` 与 manifest/Compose 三者一致；镜像须支持目标架构。

## 13. 常见问题（FAQ 摘要）

- `platform=all` 不自动兼容：两架构都要实测；Docker 镜像要 `amd64`+`arm64`。
- root：长期对外服务不得 root；安装期特权后用 `runuser -u "$TRIM_USERNAME" -- <cmd>` 降权；GPU 用 `join-groups:["video","render"]`，Docker 还需把设备映射进容器，别用 `chmod 777`/特权容器。
- 端口：`checkport=true` 检查 `service_port` 全部声明端口；Docker 应用由系统管容器，声明宿主机端口并保持 `checkport=true`。
- 启动失败：确认服务就绪再返回 0，失败原因写 `TRIM_TEMP_LOGFILE` 并非零退出；日志不得含口令/token。
- 文件路径：先规范化再按目录边界校验；防 `../`、`%2e%2e%2f`、`/vol1/share-other` 前缀伪装、符号链接；读写删分别查 ACL。
- inode 不能作长期文件标识（跨文件系统/子卷重复、删除后复用、设备号可能变化）；需跨重启识别文件系统用 UUID。
