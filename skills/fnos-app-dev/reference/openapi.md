# 统一网关与开放 API 速查

## 1. 统一网关

- 注册：入口 `gatewayPrefix=/app/{appname}`（可加子路径）+ `gatewaySocket=app.sock`。
- 转发：`/app/myapp/*` → `/var/apps/myapp/target/app.sock`（Docker 应用把 `${TRIM_APPDEST}` 挂进容器，服务在容器内监听同一 socket）。
- 网关先校验 NAS 登录态，再转发并注入：`X-Trim-Userid`、`X-Trim-Isadmin`（`true`/`false`）、`X-Trim-Username`。
- 支持 WebSocket（放在稳定子路径，如 `/app/myapp/ws`）；连接建立后绑定 `X-Trim-Userid`。
- **网关只证明登录，不做业务鉴权**；用户数据、管理接口、高风险操作仍需应用自己校验。
- 不要把客户端传的 uid 当身份；文件服务必须规范化路径、拒绝 `..`、只从预期目录取文件。

## 2. 开放 API 前置

| 项 | 要求 |
|---|---|
| 系统版本 | fnOS ≥ 1.2.0401；App ≥ 1.34.0 |
| Scope 声明 | `config/resource` 的 `api-scope` |
| JS SDK | `manifest` 必须 `micro_app=true`；npm `@trimjs/web-app` |
| 后端调用 | 仅服务端，经 Unix Socket，不暴露给前端 |

Scope 对应：`trim.file.sharedAccess`（管理员共享授权）、`trim.file.userAccess`（用户个人授权）、`trim.file.userAcl`（权限检查）、`trim.file.path`（路径转换）、`trim.system.getPlatformConfig`（平台配置）。

## 3. 前端 JS SDK

```bash
npm install @trimjs/web-app
```

```js
import { TrimApp } from '@trimjs/web-app';
const sdk = new TrimApp();
const config = await sdk.getPlatformConfig();
```

`getPlatformConfig()` 返回：`theme`(`dark|light`)、`language`、`systemLanguage?`、`appVersion?`、`systemVersion`、`format.date?`、`format.time?`。后端 `trim.system.getPlatformConfig` 只返回 `systemLanguage`、`systemVersion`。

- 宿主判断：`sdk.isWeb`（是否 Web 宿主）、`sdk.isStandaloneWeb`（是否独立浏览器页）。
- 独立浏览器：用 `openAppAuth(method, params, {target,features})`，带 `appName`、`redirectUri`（同域，如 `/app/your-app/callback.html`）、`state`（`createAuthState()` 生成并保存）；`openAppAuth` 必须由用户点击触发，页面加载/定时器里自动调用会被浏览器拦截。回调页 `parseAppAuthCallback(location.href)` 校验 state 后 `postMessage` 给原页面并 `close()`。
- 建议结合统一网关保证原页/回调同源；`_blank` 失败时保留「刷新授权状态」按钮，或改用 `_self`。
- `$on('os/theme'|'os/language')` **只支持 Web 宿主**（`isWeb===true && isStandaloneWeb===false`）。

## 4. 后端 API

```
POST /api/v1/trimapp
Unix Socket: /var/run/trim_open_gateway_apiscope.socket
Authorization: Bearer $TRIM_API_TOKEN
Content-Type: application/json
{"reqId":"1","req":"trim.system.getPlatformConfig","appName":"your-app","data":{}}
```

响应 `{reqId, code, msg, data}`，`code=0` 成功。token 每次从进程环境读取，**不持久化、不进前端、不写日志**。

| req | data | 返回 |
|---|---|---|
| `trim.system.getPlatformConfig` | `{}` | `systemLanguage`、`systemVersion` |
| `trim.file.getSharedAccessibleFolders` | `{}` | `data.paths: string[]`（管理员授权目录） |
| `trim.file.delSharedAccessibleFolder` | `{path}` | `suc` |
| `trim.file.getUserAccessibleFolders` | `{uid}` | `data.paths: string[]`（只含目录授权，不含文件） |
| `trim.file.delUserAccessibleFolder` | `{uid,path}` | `suc` |
| `trim.file.checkUserACL` | `{uid,path:string|string[]}` | `[{path,readable,writable,deletable}]`（路径不存在或无权读取→全 false） |
| `trim.file.convertPath` | `{path:string|string[],language}` | `{status,result:[{path,semanticPath}]}`；`language` 必填 |

## 5. 前端方法（对应能力）

| 方法 | 说明 |
|---|---|
| `pickSharedFile(params)` / `authorizeSharedFile(path)` | **仅管理员**；普通用户返回 `code:1 "仅管理员可进行此操作"` 或回调 `access_denied` |
| `pickUserFile({directory,accept,...})` / `authorizeUserFile(path)` | 当前用户授权；目录授权**即使传 `multiple` 也只单选**；文件授权结果不进入可查询目录列表 |
| `openFile(path)` / `showFileDetails(paths)` / `openFileManager(path)` / `openAppSetting()` / `openURL(url,target,features)` | 页面路由；不做授权/权限判断 |
| `setTitle(title)` / `setExitPageTips({title?,content?})` / `close()` / `$on('os/theme'|'os/language', cb)` | 页面交互；离开提示保存后要无参 `setExitPageTips()` 清除 |

选择器参数：`title`、`okText`、`sidebarGroup`（`myFiles`/`otherShare`/`external`/`remote`/`favorites`/`team`）、`creatable`、`disabledPaths`；文件侧另有 `multiple`、`directory`、`accept`。

## 6. 错误码

JSSDK：`0` 成功；`1000000` 内部异常；`1000001` 登录/认证失败；`1000002` 管理员权限或 Scope 不足；`1000030` 请求/路径不支持；`1000300` 应用未安装；`1000701` 路径不存在；`1003103` 应用权限校验失败；`1003201` 管理员关闭了普通用户授权。

后端 API：`200001 Invalid Params`（200/400）、`200004 Unauthorized`（401）、`200003 Forbidden`（403，查 Scope/token）、`200005 Not Found`（404，查 req/版本）、`200006 Internal Error`（200/500）。

## 7. 安全口径

- 拿到授权路径 ≠ 绕过当前用户权限；返回内容前按 `uid` 用 `checkUserACL` 判定。
- 路径必须规范化后按目录边界校验：防 `../`、编码绕过（`%2e%2e%2f`）、前缀伪装（`/vol1/share` vs `/vol1/share-other`）、符号链接。
- 读写删分别检查；不要用 inode 做长期文件标识（跨重启不稳定）。
- 独立端口暴露公网时必须自带鉴权；`TRIM_API_TOKEN` 只留在服务端。
