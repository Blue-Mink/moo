# 构建、签名与上架

## 1. fnpack

当前版本 **V1.3.4**（2026-12-03；V1.3.3 起支持打包签名）。平台：Windows x86、Linux x86/ARM、macOS Intel/Apple Silicon。

```bash
fnpack create <appname>                         # 含桌面入口
fnpack create <appname> --without-ui true       # 服务类，无入口
fnpack create <appname> --template docker       # Docker 模板
fnpack build [--directory <path>] [--key k --cert c | --nosign]
fnpack cert import -key ./developer.key -crt ./developer.crt
fnpack cert status
```

打包前会检查：`manifest` 必填字段、`config/privilege`/`config/resource` 合法 JSON、`ICON.PNG`、`ICON_256.PNG`、`app/`、`cmd/`、`wizard/`、`app/{desktop_uidir}/`。缺一即失败。

## 2. 签名（正式提交必做）

```bash
# 1) 生成私钥 + CSR（私钥不上传、不进仓库、不进 FPK）
openssl req -new -newkey rsa:2048 -nodes \
  -keyout developer.key -out developer.csr \
  -subj "/CN=fnOS Development/O=fnOS/OU=P1"
chmod 600 developer.key

# 2) 开发者中心上传 developer.csr → 下载 developer.crt

# 3) 本地导入并检查
fnpack cert import -key ./developer.key -crt ./developer.crt
fnpack cert status

# 4) 正式打包
cd myapp && fnpack build
```

- `fnpack build` 自动生成 `META-INF/signature.json`、`META-INF/checksums.json`、`META-INF/developer.crt`，不要手改。
- 本地导入只查文件/私钥/证书格式、公钥匹配、证书用途与有效期；**不联网**，导入成功≠未注销、≠归属当前账号/包名，上传与安装时另校验。
- 同一私钥换新证书：只需 `fnpack cert import -crt ./developer.crt`；换了新私钥则必须同时导入 `-key` 与 `-crt`。
- 一个开发者同时最多一张有效证书；重签要新目录、新私钥，不复用已泄露/已注销的私钥。
- 注销影响：该证书不能签新版本、手动安装可能过不了安全校验；**已发布的商店版本不受影响**。
- macOS 首次运行被拦/`killed`：按 fnpack 页「macOS 首次运行」在系统设置里允许该文件（`chmod +x` 只解决执行位，两者不同）。
- 改包内容后必须重新签名打包；**不要通过修改已签名包内文件修复问题**。

## 2.5 本地安装的签名提示（手动安装）

| 提示 | 含义 / 排查 |
|---|---|
| 未经验证应用安全提示 | 包缺可信签名（如 `--nosign`），仅本地调试可继续 |
| 安装文件校验失败 | 证书无效/已注销，或证书所有者与应用归属不一致 |
| 无法校验安装文件 | 设备网络或签名校验服务不可达，恢复后重试 |

`appcenter-cli install-fpk` **不提供**上述确认交互；正式发布必须用有效开发者证书签名的包。

## 3. 上架

1. 开发者中心提交账号申请 → 邮件激活。
2. 创建应用 → 上传签名 `.fpk` → 等待解析（解析失败不进审核队列：缺文件、包名不一致、签名问题）。
3. 补应用图标、商店截图（真实界面与核心流程，非占位图）、介绍、审核说明 → 提交审核（审核期不可编辑）。至少一个平台解析成功才可提交；解析失败常见缺文件、包名不一致、签名问题，**不要改包内文件**，重新打包上传。
4. 审核通过后版本只是「待发布」，需在开发者中心点**发布上线**才面向用户；待发布期间要换包须先**撤销版本**，改完重新走审核。
5. 更新：重新签名打包 → 上传新版本 → 审核 → 发布。

审核说明写核心功能、验证步骤、依赖条件、更新内容；截图必须是真实界面与核心流程。多平台可一次提交多个包，也可只提交一个。

## 4. 上架前检查清单

- [ ] 有效证书签名，非 `--nosign`
- [ ] `appname`/`version`/`platform`/`os_min|max_version` 与实际一致
- [ ] 安装、启动、停止、升级、卸载均实测（目标架构 + 目标系统版本）
- [ ] 普通用户无法访问未授权数据；管理接口仅管理员
- [ ] 独立端口有鉴权；网关路径只暴露必要路由
- [ ] 依赖不可用/配置错误/资源不足时有用户可读错误
- [ ] 截图、介绍、changelog 与实际功能一致
- [ ] 私钥不在项目/仓库/FPK 内

## 5. 与 fnos-cli 的分工

fnpack 负责「造包+签名」；fnos-cli 负责「装到设备+验收」。fnos-cli **不生成也不校验**签名，安装成功不代表可上架。
