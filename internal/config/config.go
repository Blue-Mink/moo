// Package config 管理 Moo 的持久化配置（数据源列表等）。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"moo/internal/secret"
)

// ── 敏感字段落盘加密（0.6.220「方案 X」）──────────────────────────────
//
// 内存里一律明文（面板客户端、通知发送直接用）；只在 **写盘时加密**、
// **读盘后解密**。加密器由 cmd/server 启动时注入（见 internal/secret）。
//
// 为避免 config → notify 的循环依赖（notify 反向 import 本包），通知渠道
// 参数的加解密由 notify 包通过 SetExtraCodec 注册钩子完成。
//
// 未注入加密器时（如单测、旧嵌入场景）行为与旧版一致：凭据明文读写。

// Codec 敏感字段加解密器（internal/secret.Sealer 满足该接口）。
type Codec interface {
	Seal(string) (string, error)
	Open(string) (string, error)
}

var codec Codec
var extraCodec func(c *Config, seal bool) (foundPlaintext bool, err error)
var migrationNeeded bool

// SetCodec 注入加解密器（启动时调用）。
func SetCodec(c Codec) { codec = c }

// SetExtraCodec 注册附加字段处理钩子（notify 渠道参数）。
// seal=true 加密、false 解密；返回「是否遇到明文」（供迁移判定）。
func SetExtraCodec(f func(c *Config, seal bool) (bool, error)) { extraCodec = f }

// CodecReady 是否已注入加解密器。
func CodecReady() bool { return codec != nil }

// SealValue / OpenValue / IsSealedValue 供 notify 包处理渠道参数。
// 未注入加密器时 Seal/Open 原样返回（保持旧行为）。
func SealValue(v string) (string, error) {
	if codec == nil {
		return v, nil
	}
	return codec.Seal(v)
}

func OpenValue(v string) (string, error) {
	if codec == nil {
		return v, nil
	}
	return codec.Open(v)
}

// IsSealedValue 判断值是否为密文（`enc:v1:` 前缀）。
func IsSealedValue(v string) bool { return secret.IsSealed(v) }

// MigrationNeeded 上次 Load 是否发现「明文凭据」——上层据此触发一次 Save
// 把存量明文改写为密文（完成后自动归 false，因为 Save 后内存值不变、
// 下次 Load 读到的是密文）。
func MigrationNeeded() bool { return migrationNeeded }

// SourceRef 是一个应用源引用（名称 + fnpack.json 地址或仓库地址）。
type SourceRef struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// IsEnabled 源是否启用（缺省启用）。
func (s SourceRef) IsEnabled() bool {
	return s.Enabled == nil || *s.Enabled
}

// Config 是 Moo 的运行时配置，持久化为 DataDir 下的 config.json。
type Config struct {
	WebPort       string      `json:"web_port"`
	Sources       []SourceRef `json:"sources"`
	DownloadDir   string      `json:"download_dir"`
	InstallVolume int         `json:"install_volume,omitempty"`
	// InstallAutoStart 新装后是否立即启动（0.6.613）：nil = 默认 true
	//（与官方 cloud 通道历史行为一致）；显式 false = 装完保持停止。
	InstallAutoStart *bool `json:"install_auto_start,omitempty"`
	// 加速源选择（auto/镜像key/direct/custom + 自定义地址）
	Mirror       string `json:"mirror,omitempty"`
	DockerMirror string `json:"docker_mirror,omitempty"`
	// MirrorIncludeDirect 0.6.321 F7：「智能选源包含直连」（#4 建议 #1 承接）。
	// 开 = probeGh 追加 direct 合成候选（探同一 pinned 资产），bestKey 可返回
	// direct = 直连参与排名；默认关 = 零行为变化（知情开启）。
	MirrorIncludeDirect bool   `json:"mirror_include_direct,omitempty"`
	CustomGitHubMirror  string `json:"custom_github_mirror,omitempty"`
	CustomDockerMirror  string `json:"custom_docker_mirror,omitempty"`
	// 0.6.521：自定义加速源支持多条（设置页「添加」可一次粘贴多行）。
	// 单值字段保留为第一条（旧代码/旧配置兼容），数组为完整列表。
	CustomGitHubMirrors []string `json:"custom_github_mirrors,omitempty"`
	CustomDockerMirrors []string `json:"custom_docker_mirrors,omitempty"`
	// 加速源自动测速间隔（0.6.148，设置页双齿轮时间选择框）：
	// Gh* = GitHub 加速组，Dk* = Docker 镜像组。0h0m（未设置）= 默认 5 分钟；
	// 非法值（越界/总分钟 <1）解析为 5 分钟，上限 24 小时。
	GhProbeHours   int `json:"gh_probe_hours,omitempty"`
	GhProbeMinutes int `json:"gh_probe_minutes,omitempty"`
	DkProbeHours   int `json:"dk_probe_hours,omitempty"`
	DkProbeMinutes int `json:"dk_probe_minutes,omitempty"`
	// 内置源列表自动同步
	SourceListURL string `json:"source_list_url,omitempty"`
	SourceListOff bool   `json:"source_list_disabled,omitempty"`
	// ListBaseURL 0.6.512：远程清单目录基址（lists/ 下 repo_list.txt /
	// recommend_list.txt / github_mirrors.txt / docker_mirrors.txt 四份纯文本）。
	// 空串=DefaultListBaseURL。读取顺序：基址新文件 → 根目录旧地址（兼容
	// ≤0.6.511 写死根路径的老客户端，也便于回滚）。
	ListBaseURL string `json:"list_base_url,omitempty"`
	// HiddenMirrors 0.6.512：本机屏蔽的加速源 key（设置页「删除默认源」用）。
	// 只影响本机展示与候选，远端清单更新不会把它顶回来；「恢复」= 清空。
	HiddenMirrors []string `json:"hidden_mirrors,omitempty"`
	// RecommendListURL 0.6.379：发现页推荐位清单地址（每行 `appname@源名`，
	// `#` 注释；空串=用 DefaultRecommendListURL）。运行时改设置即时生效，
	// 改清单不需要重建 FPK。留空不写内网地址——测试用设置项覆盖。
	RecommendListURL string `json:"recommend_list_url,omitempty"`
	// AboutListsURL 0.6.384：关于页远程清单目录。目录下三个文件：
	// changelog.md（更新日志）/ docs.md（文档和技能）/ devdocs.md（开发者文档）。
	// 空串=DefaultAboutListsURL。改清单不需要重建 FPK；远程不可用时
	// 更新日志回落构建内嵌文本，文档卡隐藏。
	AboutListsURL string `json:"about_lists_url,omitempty"`
	// 自更新发布端点覆盖（0.6.607）：默认空 = 官方 GitHub。仅供内网演练
	// （如自建 Gitea）把探测源指到别处。自更新验签仍是 go:embed 内嵌
	// minisign 公钥 + .sha256 双校验（fail-closed），指向其它源最多只能让
	// 更新失败，无法安装未经发布机私钥签名的包。
	// base 填站点根（如 http://192.0.2.10:3033），代码自动拼 /api/v1。
	SelfUpdateBase string `json:"self_update_base,omitempty"`
	SelfUpdateRepo string `json:"self_update_repo,omitempty"`
	// 0.6.325 安全加固 R1：允许「源列表同步」添加非公共地址（内网/环回）的源。
	// 默认 false = 远端清单里的非公共地址一律跳过（防清单驱动 SSRF）；
	// 管理员显式手工添加源（应用源页输入框）不受此开关影响。
	SourceListAllowPrivate bool `json:"source_list_allow_private,omitempty"`
	// 应用源自动监测（设置页「应用源自动监测」开关，off=停用该策略）：
	// 每轮全量刷新后，成功但 0 应用连续 5 次的源自动停用，空源在源列表沉底。
	SourceAutoCareOff bool `json:"source_auto_care_disabled,omitempty"`
	// aria2c 可执行文件路径（空 = 自动探测 fnOS 内置/通用路径；设为 "off" 禁用）
	Aria2Bin string `json:"aria2_bin,omitempty"`
	// 应用源自动检查间隔（小时）。0 按默认 24 小时。
	CheckIntervalHours int `json:"check_interval_hours,omitempty"`
	// 自动更新应用：周期源刷新后对「有更新」的已装应用自动走标准更新管线
	// （官方应用走平台 cloud 通道、社区应用走 FPK 升级管线，均保留 @appdata）。
	// 排除商店自身（moo，防自更新环）。依赖 Moo 服务保持运行。
	AutoUpdate bool `json:"auto_update,omitempty"`
	// AutoUpdateDepPolicy 自动更新遇到「依赖占用」时的策略（0.6.548）：
	// 平台在升级被运行中应用依赖的运行时（nodejs_v22/v24 等）时会拒绝覆盖并
	// 记 16006 `dependent app not stopped`。此前自动更新只能失败/跳过。
	//   ""/skip = 保持原样：不碰任何应用，留用户手动处理（默认，零行为变化）
	//   notify  = 同上跳过，但每轮首次推一条「N 个应用因依赖占用未更新」通知
	//   stop    = 依赖方全部在 AutoUpdateDepAllow 内且处于免打扰时段内时，
	//             停用 → 升级 → 自动恢复；任一条不满足则整体跳过（等同 notify）
	AutoUpdateDepPolicy string `json:"auto_update_dep_policy,omitempty"`
	// AutoUpdateDepAllow 允许「自动停用」的应用名（daemon appName，比较大小写
	// 不敏感）。默认空 = 任何应用都不会被自动停用——安全默认，由用户显式勾选；
	// 只有全部依赖方都在名单内才会动手（部分允许 = 停不完仍会 16006）。
	AutoUpdateDepAllow []string `json:"auto_update_dep_allow,omitempty"`
	// AutoUpdateWindowStart / End 免打扰时段（HH:MM，分钟粒度，支持跨零点）。
	// 空 = 默认 00:00 / 23:59（= 全天不限）。仅 AutoUpdateDepPolicy="stop" 生效：
	// 只 gate「自动停用依赖」这一步，不改变 CheckIntervalHours 的轮次语义。
	AutoUpdateWindowStart string `json:"auto_update_window_start,omitempty"`
	AutoUpdateWindowEnd   string `json:"auto_update_window_end,omitempty"`
	// HiddenApps 应用级「禁用」（0.6.326 溯源批次）：存卡片 key，上限 500
	//（同忽略更新/收藏）。语义=从列表/搜索/推荐消失；已安装的禁用卡仍在
	// 列表（前端按 user_hidden 过滤、已安装 tab 保留，保证可恢复），
	// 详情按 key 仍可达。仅展示层，不改更新判定。
	HiddenApps []string `json:"hidden_apps,omitempty"`
	// AutoCorrect 自动纠正（0.6.326 引入；0.6.326x 起**已弃用**）：语义已并入
	// UpdatePolicy="upstream"（强制上游）。字段仅为向后兼容保留——读取旧配置
	// 时为 true 即等价 upstream（见 internal/api resolveUpdateTargetSelection）；
	// 保存设置后恒为 false，新代码勿再写入。
	AutoCorrect bool `json:"auto_correct,omitempty"`
	// CatalogLanguage 目录语言（0.6.269）：""/auto = 跟随请求 Accept-Language；
	// 显式值（zh-CN / en-US）固定。后台协程无请求上下文时按此值/默认。
	CatalogLanguage string `json:"catalog_language,omitempty"`
	// UpdatePolicy 已装应用跨源更新判定策略（0.6.272，设置页三选一）：
	// ""/strict = 只认安装源自身最新（0.6.174 默认，零变化）；
	// origin = 同一发布仓库（download_url 归一 owner/repo）的新版也算；
	// lineage = origin 之外 maintainer / distributor 相等也算同宗。
	// 平台跟踪应用（sourceID 非空 / official）不受影响。
	UpdatePolicy string `json:"update_policy,omitempty"`
	// DedupPolicy 列表去重展示策略（0.6.575 两档化；仅展示层）：
	// ""/all = 全部卡片照旧（默认，不去重，零变化）；
	// one = 每个 appname 只留一张代表卡（代表卡优先「非搬运」的真实项目源）。
	// 旧「标准档」merge 已取消：读到/写入时一律归一为 one
	//（NormalizeDedupPolicy），存量配置无需手工改。
	// 只并展示身份，不动版本/更新判定（数据层全量卡仍在，详情按 key 可达）。
	DedupPolicy string `json:"dedup_policy,omitempty"`
	// 本机安装次数（appname → 经 moo 安装/更新的累计次数）。
	// 第三方源应用无全局下载量数据，列表/详情用「本机 N 次」回退展示。
	LocalInstalls map[string]int `json:"local_installs,omitempty"`
	// 内嵌 Docker 镜像加速引擎（iStoreEnhance）开关
	// 官方应用中心直连（面板账号）
	PanelEnabled  bool   `json:"panel_enabled,omitempty"`
	PanelUsername string `json:"panel_username,omitempty"`
	PanelPassword string `json:"panel_password,omitempty"`
	// GithubToken 可选 GitHub API token（0.6.334）：溯源用的 fork 关系查询
	// 从匿名 60 次/小时提到 5000 次/小时，冷装可在 2 分钟内补满。空 = 匿名。
	// 与面板口令同口径：落盘为 enc:v1 密文，绝不写日志、绝不下发前端。
	GithubToken string `json:"github_token,omitempty"`
	// OfficialSessionEncrypt 2026-11-26（加固 B2）：官方源 OAuth 会话文件
	//（official_session.json）是否加密落盘。**opt-in，默认 false = 零变化**。
	// 开 = 外层仍是合法 JSON 外壳 {"v":2,"enc":"enc:v1:…"}（旧版本 Unmarshal
	// 后 access_token 为空 → 干净地显示「未连接」，不报解析错误）；
	// 关 = 沿用明文（旧版本写的文件也照旧可读）。
	// 注意：密钥（.moo-secret.key）与密文同目录，整目录备份仍可解密——
	// 加密是纵深，主修复是备份脚本排除该文件。
	OfficialSessionEncrypt bool `json:"official_session_encrypt,omitempty"`
	// OfficialScopeMode 2026-11-26（加固 A）：官方源 OAuth 授权范围偏好。
	// "" / "full" = 完整权限（默认，与历史行为一致）；"minimal" = 仅应用中心
	//（只读官方目录与版本信息）。**只影响下一次发起授权**，不影响已连接的会话；
	// 旧版本读到此键会忽略（未知字段），旧客户端永远请求完整权限。
	// 写侧（PUT settings）只接受 full/minimal/""，其它值整单拒绝；读侧非法值按 full。
	OfficialScopeMode string `json:"official_scope_mode,omitempty"`
	// 运行期状态（不落盘，0.6.220）：有凭据存在但解不开（换机/密钥文件丢失）
	// → 已按「未设置」处理；设置页据此提示用户重填，而不是静默失效。
	SecretDecryptFailed bool   `json:"-"`
	PanelBaseURL        string `json:"panel_base_url,omitempty"`
	// CSPEnforce（0.6.686 P1）：完整 CSP 强制开关。false/缺省 = Report-Only
	// （观察阶段，只上报不拦截）；true = 以强制 Content-Security-Policy 下发。
	// 环境变量 MOO_CSP_ENFORCE=1/0 优先于本字段（部署脚本/隔离实例 A/B 用）。
	CSPEnforce bool `json:"csp_enforce,omitempty"`
	// 设置备份目录（config.json 全量快照的存放位置；空 = 本机应用数据目录下 backups/）。
	// 可选 /volN 下共享目录 = 外部存储，手机/电脑可同步备份走。
	BackupDir string `json:"backup_dir,omitempty"`
	// 自动备份：开启后每 BackupIntervalDays 天写一份快照（0 = 默认 7 天）
	BackupAuto         bool `json:"backup_auto,omitempty"`
	BackupIntervalDays int  `json:"backup_interval_days,omitempty"`
	// Moo 应用缓存自动清理：>0 = 每 CacheCleanEveryDays 天删除应用缓存
	// （图标/README 等）中超过 CacheCleanDays 天的文件（0 = 关闭）。
	// 只动 @appdata/moo/cache，绝不触碰已下载 FPK 与已安装应用。
	CacheCleanDays      int `json:"cache_clean_days,omitempty"`
	CacheCleanEveryDays int `json:"cache_clean_every_days,omitempty"`
	// 日志页显示行数（0.6.261：此前纯前端本地态，切 tab 即复位 200）。
	// 0/缺省 = 未设置（前端按默认 200 处理）。
	LogLines int `json:"log_lines,omitempty"`
	// 科学加速（0.6.206，加速源设置末卡片）：GitHub 上游流量的本机代理
	// （http/https/socks4/socks5，如 socks5://127.0.0.1:1080）。
	// 仅 GitHub 域名改道，镜像/其余流量直连；地址只存本机配置不外发。
	ProxyEnabled bool   `json:"proxy_enabled,omitempty"`
	ProxyURL     string `json:"proxy_url,omitempty"`
	// 应用收藏（目录 key = appname 或 appname@源名，同名共存时带源后缀）。
	// 列表/详情星标切换；发现页「收藏列表」按此渲染。上限 500 条防误操作膨胀。
	Favorites []string `json:"favorites,omitempty"`
	// 应用源收藏（关注源，0.6.143）：源名列表；源行星标切换。
	// 关注源新增应用时触发 favorite_source_apps 事件通知。
	FavoriteSources []string `json:"favorite_sources,omitempty"`
	// 忽略更新（0.6.181）：appname 列表，顺序 = 忽略先后；发现页「忽略更新」
	// 列表按此渲染。被忽略应用更新信号在目录层抑制（has_update 置假），
	// 更新角标/计数/自动更新/更新摘要通知全部自动排除。
	UpdateIgnored []string `json:"update_ignored,omitempty"`
	// 通知设置（0.6.121「通知设置」tab，形式对齐 fn-knock 事件中心：渠道/规则/记录）。
	// NotifyEnabled 总开关；指针 nil = 默认开（老配置无此字段时行为不变）。
	NotifyEnabled *bool `json:"notify_enabled,omitempty"`
	// 逐事件开关：key = 事件 key，false = 关闭；key 缺失 = 用目录缺省。
	NotifyEvents map[string]bool `json:"notify_events,omitempty"`
	// 通知渠道（外部推送：企微/钉钉/飞书/Server酱/PushPlus/Bark/通用 Webhook）。
	// 参数在 Params（0.6.220 起敏感字段加密落盘 enc:v1:；GET 返回时脱敏）。
	// 内存里始终是明文，加密只作用于写盘（见本文件顶部「敏感字段落盘加密」）。
	NotifyChannels []NotifyChannel `json:"notify_channels,omitempty"`
	// 通知详情页基础地址（0.6.144，卡片形式跳转用）：
	// 卡片消息的跳转链接 = {NotifyViewBase}/api/notify-view/{id}?t={token}。
	// 如 http://<NAS_IP>:8090（appcenter 网关）或 fn-knock 公网域名；
	// 空 = 未配置，卡片形式自动降级为默认 markdown。
	NotifyViewBase string `json:"notify_view_base,omitempty"`
	// 资源告警阈值：内存 MB（0 = 默认 256）；CPU 百分比（0 = 默认 80）。
	// 仅当事件 resource_mem_alert / resource_cpu_alert 开启时生效。
	NotifyMemAlertMB  int `json:"notify_mem_alert_mb,omitempty"`
	NotifyCPUPctAlert int `json:"notify_cpu_alert_pct,omitempty"`
	// 收藏应用「有更新」推送去重：app key → 已通知过的版本（防每轮重复推）。
	NotifyFavNotified map[string]string `json:"notify_fav_notified,omitempty"`
	// 溯源纠正（upstream_corrected）推送去重：appname → 已通知过的上游目标
	// 版本。同一应用同一上游版本只推一次；上游再发新版（目标版本变化）才再推。
	NotifyUpstreamNotified map[string]string `json:"notify_upstream_notified,omitempty"`
	// 关注源「新增应用」推送去重（0.6.143）：源名 → 已见过的应用 key 集合。
	// 首次关注记基线不推，之后每个 源×应用 只推一次。
	NotifyFavSourceSeen map[string]map[string]bool `json:"notify_fav_source_seen,omitempty"`
	// 关注源报表（0.6.190）：源名 → 上一轮应用集合（key → 「展示名（版本）」）。
	// 本轮集合与其比对 → 有新增/移除才推报表（总数 + 全清单 + 变化项）；
	// 首次关注记基线不推（与 NotifyFavSourceSeen 同款语义）。
	NotifyFavSourcePrev map[string]map[string]string `json:"notify_fav_source_prev,omitempty"`
	// 源同步轮次状态（D1/D2/E1 去重用；重启后沿用，防重复告警）。
	NotifyPrevFailed map[string]bool `json:"notify_prev_failed,omitempty"`
	NotifyPrevTotal  int             `json:"notify_prev_total,omitempty"`
	// 0.6.133：源同步摘要 / 应用更新摘要的去重指纹（内容不变不重复推）
	NotifyPrevSummaryFP string `json:"notify_prev_summary_fp,omitempty"`
	NotifyPrevUpdatesFP string `json:"notify_prev_updates_fp,omitempty"`
	// 通知记录：实际通知流水（含各渠道发送结果），上限 NotifyLogCap 条（先进先出）。
	NotifyLog []NotifyLogEntry `json:"notify_log,omitempty"`
	// 欢迎语首启标记（0.6.155）：非 0 = 安装后首次启动已自动推送过
	// 「欢迎使用Moo」（重启/升级不重复）；0 = 尚未发送。手动重发不受此字段影响。
	WelcomeSentAt int64 `json:"welcome_sent_at,omitempty"`
	// Dock 主导航排序（0.6.122）：4 个 tab key 的自定义顺序；空 = 默认顺序。
	// 非法值（非全排列）在后端解析时回退默认，不信任前端。
	DockOrder []string `json:"dock_order,omitempty"`
	// 设置页 tab 排序：6 个 tab key 的自定义顺序；同上。
	SettingsTabOrder []string `json:"settings_tab_order,omitempty"`
}

// 加速源自动测速间隔（0.6.148）。默认 5 分钟（与 0.6.62 起的行为一致）；
// 0h0m = 未设置 → 默认；越界或总分钟 <1 = 非法 → 默认；上限 24 小时。
const DefaultProbeIntervalMinutes = 5

func (c *Config) GhProbeIntervalMinutes() int {
	return probeIntervalMinutes(c.GhProbeHours, c.GhProbeMinutes)
}

func (c *Config) DkProbeIntervalMinutes() int {
	return probeIntervalMinutes(c.DkProbeHours, c.DkProbeMinutes)
}

func probeIntervalMinutes(h, m int) int {
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return DefaultProbeIntervalMinutes
	}
	mins := h*60 + m
	if mins < 1 {
		return DefaultProbeIntervalMinutes
	}
	if mins > 24*60 {
		mins = 24 * 60
	}
	return mins
}

// NotifyLogCap 通知记录条数上限（防 config.json 膨胀）。
const NotifyLogCap = 200

// NotifyLogEntry 一条通知记录（时间戳为 Unix 秒）。
type NotifyLogEntry struct {
	TS    int64  `json:"ts"`
	Event string `json:"event"` // 事件 key（见 api 包 notifyEventCatalog）
	Msg   string `json:"msg"`
	OK    bool   `json:"ok"`
	// Content 完整通知正文（0.6.143：应用内记录用，方格折叠卡展示；
	// 外部渠道发的可能是其紧凑版，两者可不同）。
	Content  string            `json:"content,omitempty"`
	Channels map[string]string `json:"channels,omitempty"` // 渠道名 → 错误信息；空 = 未发/全成功
	// ID/Token 详情页短链（0.6.144，卡片形式跳转用）：
	// {NotifyViewBase}/api/notify-view/{ID}?t={Token}，token 校验防伪。
	ID    string `json:"id,omitempty"`
	Token string `json:"token,omitempty"`
}

// NotifyChannel 一个外部推送渠道（0.6.121）。
type NotifyChannel struct {
	ID      string            `json:"id"`
	Type    string            `json:"type"` // wecom|dingtalk|feishu|serverchan|pushplus|bark|webhook
	Name    string            `json:"name"`
	Enabled bool              `json:"enabled"`
	Params  map[string]string `json:"params,omitempty"`  // 连接参数（webhook_url/sendkey/token/...）
	Timeout int               `json:"timeout,omitempty"` // 秒，0 = 默认 10
	// Format 消息形式（0.6.144；0.6.177 全部渠道生效，webhook 除外）：
	// ""/markdown = 默认；markdown_v2 = 表格/富文本形式（企微 markdown_v2 表格；
	// 钉钉/飞书不支持表格→列表呈现）；card = 卡片（企微 text_notice / 钉钉
	// actionCard / 飞书 interactive / Server酱询链接行 / PushPlus html链接 / Bark url
	// 点击跳转，需 NotifyViewBase 详情页地址，未配置时自动降级默认形式）。
	Format string `json:"format,omitempty"`
	// Verbosity 通知信息长度（0.6.175，全部渠道生效，与 Format 正交）：
	// ""/friendly = 友好（默认，现有行为：Top5/前 8 条等紧凑摘要）；
	// concise = 简洁（只发关键内容，如源同步摘要只发「应用源 N 个 | 应用 M 个」）；
	// full = 完整详细（全部信息不截断不隐藏；超渠道单条长度上限时按行截断并显式标注）。
	Verbosity string `json:"verbosity,omitempty"`
}

// IsNotifyEnabled 通知总开关（缺省开）。
func (c *Config) IsNotifyEnabled() bool {
	return c.NotifyEnabled == nil || *c.NotifyEnabled
}

// IsNotifyEventOn 单事件开关（缺省开；仅显式 false 为关）。
func (c *Config) IsNotifyEventOn(key string) bool {
	if c.NotifyEvents == nil {
		return true
	}
	on, ok := c.NotifyEvents[key]
	return !ok || on
}

// DefaultSourceListURL 内置的应用源列表（每行一个 GitHub 仓库地址）。
// 0.6.316+：弃用 710850609/FnDepot 的 repo_list.txt（117 条），改用 moo 仓
// 自带的精选清单 repo_list.txt（0.6.316 起 20 条 → 0.6.326 起 21 条，Blue-Mink 维护），
// 「立即同步源列表」只认这份清单。**2026-11-26 按用户令收敛为 24 条**（21 条基础
// 精选 + 3 个自带索引的应用源）：中间曾扩到 96/105 条，源过多影响首屏与刷新开销，
// 现与内置默认源（default_sources.txt）同步收敛。
const DefaultSourceListURL = "https://raw.githubusercontent.com/Blue-Mink/moo/main/repo_list.txt"

// DefaultRecommendListURL 0.6.379：发现页推荐位清单（纯文本，一行一条，
// 格式 `appname@源名`，`#` 注释）。与 repo_list.txt 同一套拉取/镜像链逻辑；
// 顺序即展示顺序，目录里找不到的条目直接跳过（不留空位、不随机补位）。
const DefaultRecommendListURL = "https://raw.githubusercontent.com/Blue-Mink/moo/main/recommend_list.txt"

// DefaultAboutListsURL 0.6.384：关于页远程清单目录（changelog.md / docs.md /
// devdocs.md）。与 repo_list.txt 同一套拉取/镜像链逻辑；改清单免重建 FPK。
const DefaultAboutListsURL = "https://raw.githubusercontent.com/Blue-Mink/moo/main"

// DefaultListBaseURL 0.6.512：远程清单目录（lists/）。应用源 / 推荐位 /
// GitHub 加速源 / Docker 加速源四份纯文本清单集中在这里，改清单不再重建 FPK。
// 根目录的 repo_list.txt / recommend_list.txt 保留一版作为兼容副本——≤0.6.511
// 的客户端把根路径写死在代码里，文件一搬走它们就 404。
const DefaultListBaseURL = "https://raw.githubusercontent.com/Blue-Mink/moo/main/lists"

// DefaultBlacklistURL 2026-11-22：远端「下架黑名单」（开发者维护的 JSON）。
// 主地址 = DefaultListBaseURL + "blacklist.json"（lists/ 目录），本常量是
// 根目录兼容副本（与 mirrors / 推荐清单同款回落）。改文件即生效、不发版。
const DefaultBlacklistURL = "https://raw.githubusercontent.com/Blue-Mink/moo/main/blacklist.json"

// ListFileURLs 返回某份清单的候选地址：基址新路径优先，legacy 旧地址兜底。
// legacy 传空表示没有历史地址（例如两份镜像清单只有新路径）。
func ListFileURLs(base, name, legacy string) []string {
	b := strings.TrimSpace(base)
	if b == "" {
		b = DefaultListBaseURL
	}
	b = strings.TrimRight(b, "/")
	out := []string{b + "/" + name}
	if legacy != "" && strings.TrimRight(legacy, "/") != out[0] {
		out = append(out, legacy)
	}
	return out
}

// Default 返回默认配置（含默认社区源：首装即有可浏览目录）。
func Default() *Config {
	return &Config{
		WebPort:     "38100",
		DownloadDir: "downloads",
		// 0.6.247：首装实际填充内置默认源全集（见 main.go，0.6.316 起 20 源）；
		// 这两个种子仅作内置列表缺失时的兜底，地址必须带协议。
		Sources: []SourceRef{
			{Name: "Blue-Mink", URL: "https://github.com/Blue-Mink/FnDepot"},
			{Name: "ew", URL: "https://github.com/EWEDLCM/FnDepot"},
		},
	}
}

// Path 返回配置文件路径。
func Path(dataDir string) string {
	return filepath.Join(dataDir, "config.json")
}

// Load 从 dataDir 读取配置；不存在或损坏时返回默认配置。
// NormalizeDedupPolicy 归一列表去重策略（0.6.575 两档化）：
// "one" → "one"；已取消的旧「标准档」"merge" → "one"（语义最接近的档位）；
// 其余（"" / 脏值）→ "all"（安全默认：一张卡都不隐藏）。
//
// 读取与写入两侧都归一：存量 config.json 里的 merge 不必等用户点设置页，
// 启动即按去重档工作；旧前端（浏览器缓存着三档胶囊）提交 merge 也不会被 400。
func NormalizeDedupPolicy(p string) string {
	switch strings.TrimSpace(p) {
	case "one", "merge":
		return "one"
	default:
		return "all"
	}
}

func Load(dataDir string) (*Config, error) {
	cfg := Default()
	raw, err := os.ReadFile(Path(dataDir))
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return Default(), nil // 配置损坏不致命，回退默认
	}
	cfg.DedupPolicy = NormalizeDedupPolicy(cfg.DedupPolicy)
	openSecrets(cfg)
	return cfg, nil
}

// openSecrets 就地解密敏感字段（0.6.220）；解不开的按「未设置」处理并打
// 标记，绝不因此让启动失败——最坏情况是官方源不可用、需用户重填一次口令。
func openSecrets(cfg *Config) {
	migrationNeeded = false
	if codec == nil {
		return
	}
	if cfg.PanelPassword != "" {
		if secret.IsSealed(cfg.PanelPassword) {
			if plain, err := codec.Open(cfg.PanelPassword); err == nil {
				cfg.PanelPassword = plain
			} else {
				log.Printf("面板口令解密失败（密钥变化或密文损坏），已按未设置处理，请在设置页重新填写: %v", err)
				cfg.PanelPassword = ""
				cfg.SecretDecryptFailed = true
			}
		} else {
			migrationNeeded = true // 存量明文：下次 Save 自动改写为密文
		}
	}
	if cfg.GithubToken != "" {
		if secret.IsSealed(cfg.GithubToken) {
			if plain, err := codec.Open(cfg.GithubToken); err == nil {
				cfg.GithubToken = plain
			} else {
				log.Printf("GitHub token 解密失败（密钥变化或密文损坏），已按未设置处理，请在应用源页重新填写: %v", err)
				cfg.GithubToken = ""
			}
		} else {
			migrationNeeded = true // 存量明文：下次 Save 自动改写为密文
		}
	}
	if extraCodec != nil {
		if found, err := extraCodec(cfg, false); err != nil {
			log.Printf("通知渠道凭据解密出错: %v", err)
		} else if found {
			migrationNeeded = true
		}
	}
}

// storageCopy 返回用于落盘的副本：敏感字段加密，其余原样；**内存实例不被改写**
// （面板客户端/通知发送始终拿到明文）。
//
// 2026-11-28 安全加固 P2：任一敏感字段加密失败即**返回错误、整份拒绝落盘**
// —— 磁盘上的 config.json 原样不动（旧密文保留），绝不退化成明文写盘。
// 历史行为是「打一行日志后照写明文」，在密钥损坏（缺失/长度不对/不可读）
// 且用户重填凭据时会把口令与 token 明文落盘，备份/贴图/运维脚本带走即泄露。
// 调用点多为 `_ = cfg.Save(...)`（丢返回值），故计数 + 日志都在 Save 内闭环。
func (c *Config) storageCopy() (*Config, error) {
	snap := *c
	if c.NotifyChannels != nil {
		snap.NotifyChannels = make([]NotifyChannel, len(c.NotifyChannels))
		copy(snap.NotifyChannels, c.NotifyChannels)
		for i := range snap.NotifyChannels {
			if c.NotifyChannels[i].Params == nil {
				continue
			}
			m := make(map[string]string, len(c.NotifyChannels[i].Params))
			for k, v := range c.NotifyChannels[i].Params {
				m[k] = v
			}
			snap.NotifyChannels[i].Params = m
		}
	}
	if codec != nil {
		var failed []string
		if snap.PanelPassword != "" {
			if sealed, err := codec.Seal(snap.PanelPassword); err == nil {
				snap.PanelPassword = sealed
			} else {
				failed = append(failed, "面板口令: "+err.Error())
			}
		}
		if snap.GithubToken != "" {
			if sealed, err := codec.Seal(snap.GithubToken); err == nil {
				snap.GithubToken = sealed
			} else {
				failed = append(failed, "GitHub token: "+err.Error())
			}
		}
		if extraCodec != nil {
			if _, err := extraCodec(&snap, true); err != nil {
				failed = append(failed, "通知渠道凭据: "+err.Error())
			}
		}
		if len(failed) > 0 {
			return nil, fmt.Errorf("凭据加密不可用，拒绝写盘（不会落明文，磁盘配置保持不变）: %s", strings.Join(failed, "; "))
		}
	}
	return &snap, nil
}

// Save 将配置写回 dataDir（目录不存在时创建）；敏感字段在此加密（0.6.220）。
//
// 2026-11-26（批次 B）：写盘前过 CheckDataDir —— 各处调用点多为
// `_ = cfg.Save(dataDirOf(s))`（忽略返回值），所以守卫必须在函数内部生效并
// 自己打日志，否则「拒绝」会被静默吞掉、写盘照旧。
// 0.6.574（P1-c）：写盘失败可观测。
//
// 39 个 Save 调用点里有 32 个写成 `_ = s.cfg().Save(...)`（丢返回值），守卫
// 拒绝或写盘失败时只留一行日志、界面照常 200 —— 用户看到「保存成功」，重启
// 后发现设置回退。这里累计两类计数，供 /api/health、通知与设置页横幅使用；
// 日志也按类别分开，避免「拒绝写入」和「磁盘满」混在一起。
var (
	saveRejected  atomic.Int64 // 被数据目录守卫拒绝
	saveFailed    atomic.Int64 // 通过守卫但真正写盘失败（权限/磁盘/IO）
	saveInsecure  atomic.Int64 // 凭据加密不可用而拒绝写盘（P2：不落明文）
	savePlaintext atomic.Int64 // 密钥不可用（codec==nil）但仍有凭据 → 本次将明文落盘（0.6.584 观测量）
)

// SaveStats 返回 (守卫拒绝次数, 写盘失败次数)，进程内自增、不落盘。
func SaveStats() (rejected, failed int64) {
	return saveRejected.Load(), saveFailed.Load()
}

// SaveInsecureCount 因「凭据加密不可用」而拒绝写盘的次数（2026-11-28 P2）。
// 与 SaveStats 分开计数：这是安全降级被拦下，不是磁盘故障。
func SaveInsecureCount() int64 { return saveInsecure.Load() }

// SavePlaintextCount 因「加密器未注入（codec==nil）且配置含凭据」而明文落盘的次数
// （0.6.584，缺陷 ③ 方案丙第①步：只观测，不改变写盘行为）。
func SavePlaintextCount() int64 { return savePlaintext.Load() }

// hasSecrets 配置里是否存在需要在落盘时加密的凭据。
func (c *Config) hasSecrets() bool {
	return c.PanelPassword != "" || c.GithubToken != "" || len(c.NotifyChannels) > 0
}

// ErrPlaintextSecrets 密钥不可用（codec==nil）而本次保存会引入**新的明文凭据**时返回。
// 0.6.585（缺陷 ③ 收口）：只拒绝「危险变更」，非敏感改动仍可正常保存。
var ErrPlaintextSecrets = errors.New("凭据加密不可用（密钥缺失或损坏）：为避免明文落盘，本次包含新凭据的保存已拒绝；请恢复密钥后重试")

// plaintextSecretsChanged 判断 codec 不可用时，本次保存是否引入了新的明文凭据。
// 与磁盘原值逐项比较：值没变（写回原密文）、清空、或仅改名 → 不算危险。
func (c *Config) plaintextSecretsChanged(dataDir string) bool {
	var stored struct {
		PanelPassword  string          `json:"panel_password"`
		GithubToken    string          `json:"github_token"`
		NotifyChannels []NotifyChannel `json:"notify_channels"`
	}
	if raw, err := os.ReadFile(Path(dataDir)); err == nil {
		_ = json.Unmarshal(raw, &stored) // 解析失败按「无原值」处理（更严格）
	}
	if c.PanelPassword != "" && c.PanelPassword != stored.PanelPassword {
		return true
	}
	if c.GithubToken != "" && c.GithubToken != stored.GithubToken {
		return true
	}
	prev := make(map[string]map[string]string, len(stored.NotifyChannels))
	for _, ch := range stored.NotifyChannels {
		prev[ch.ID] = ch.Params
	}
	for _, ch := range c.NotifyChannels {
		for k, v := range ch.Params {
			if v == "" || strings.HasPrefix(v, "****") {
				continue // 空值=清除（安全）；****=脱敏回显未改动
			}
			if old, ok := prev[ch.ID]; !ok || old[k] != v {
				return true
			}
		}
	}
	return false
}

// hasUnsealedSecrets 是否会把「未加密的凭据」写进配置文件（历史明文 / 密钥坏时的原值）。
func (c *Config) hasUnsealedSecrets() bool {
	if c.PanelPassword != "" && !secret.IsSealed(c.PanelPassword) {
		return true
	}
	if c.GithubToken != "" && !secret.IsSealed(c.GithubToken) {
		return true
	}
	for _, ch := range c.NotifyChannels {
		for _, v := range ch.Params {
			if v != "" && !secret.IsSealed(v) {
				return true
			}
		}
	}
	return false
}

func (c *Config) Save(dataDir string) error {
	if err := CheckDataDir(dataDir); err != nil {
		saveRejected.Add(1)
		log.Printf("[datadir] 拒绝写入 %s: %v", dataDir, err)
		return err
	}
	// 0.6.585（缺陷 ③ 收口）：密钥不可用（codec==nil）时——
	//  · 本次提交引入了新凭据 → 拒绝写盘（磁盘保持不变，绝不落明文）；
	//  · 只改非敏感字段（凭据原样写回原密文）→ 照常保存，不影响可用性。
	if codec == nil && c.hasSecrets() {
		if c.plaintextSecretsChanged(dataDir) {
			saveInsecure.Add(1)
			log.Printf("[security] 凭据加密不可用且本次提交包含新凭据：拒绝写盘（不会落明文，磁盘配置保持不变）")
			return ErrPlaintextSecrets
		}
		if c.hasUnsealedSecrets() {
			savePlaintext.Add(1)
			log.Printf("[security] 凭据加密不可用，本次保存仍会写入历史明文凭据（未新增）；请修复密钥后重填")
		}
	}
	// P2：先加密、后落盘——拒绝时连目录都不创建，零副作用。
	snap, cerr := c.storageCopy()
	if cerr != nil {
		saveInsecure.Add(1)
		log.Printf("[security] %v", cerr)
		return cerr
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		saveFailed.Add(1)
		log.Printf("[datadir] 建目录失败 %s: %v", dataDir, err)
		return err
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		saveFailed.Add(1)
		log.Printf("[datadir] 序列化配置失败 %s: %v", dataDir, err)
		return err
	}
	p := Path(dataDir)
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		saveFailed.Add(1)
		log.Printf("[datadir] 写盘失败 %s: %v", p, err)
		return err
	}
	// 0.6.215 折中 P0：WriteFile 的 mode 仅对新建文件生效——显式 chmod 存量
	// 文件（config 含面板口令/企微 webhook key 等凭据，不依赖 umask/平台默认）。
	if err := os.Chmod(p, 0o600); err != nil {
		saveFailed.Add(1)
		log.Printf("[datadir] 权限设置失败 %s: %v", p, err)
		return err
	}
	return nil
}

// DataDir 按优先级解析数据目录：MOO_DATA > TRIM_PKGVAR > ./moo-data。
func DataDir() string {
	if d := os.Getenv("MOO_DATA"); d != "" {
		return d
	}
	if d := os.Getenv("TRIM_PKGVAR"); d != "" {
		return d
	}
	return "./moo-data"
}

// MOODataExplicit 数据目录是否由显式 MOO_DATA 指定（自监控/日志用）。
func MOODataExplicit() bool { return os.Getenv("MOO_DATA") != "" }

// CheckDataDir 2026-11-26（安全/健壮性批次 B）：校验「这次要写的目录」来源。
//
// 背景：未显式给 MOO_DATA 时 DataDir() 会继承 TRIM_PKGVAR。若进程不是在
// appcenter 里拉起的（调试 / 容器 / 测试 / 误启动），该变量可能指向**别的
// 应用**的数据目录，Moo 会把 config.json / operations.json /
// blacklist_last.json 写进去（实测把某目录的 operations.json 覆盖成 []）。
//
// 规则（按顺序）：
//  1. MOO_DATA 显式指定 → 信任（独立实例/调试的正式通道）；
//  2. MOO_ALLOW_FOREIGN_DATA=1 → 显式放行（特殊部署）；
//  3. dir 与继承的 TRIM_PKGVAR 是**同一路径**（Clean 后相等）时，目录名必须
//     是 moo（appcenter 按 appname 建目录）；不同路径一律放行。
//
// 为什么限定「同一路径」而不是「env 像别人的目录就全拒」：本函数有三个调用
// 场景，只有第一种是 env 直接决定落点，后两种必须放行，否则单测往临时目录
// 写也会被误杀：
//   - 启动（cmd/server/main.go）：dir = DataDir()，走 TRIM_PKGVAR 时就是 env
//     本身 → 命中判定，目录名非 moo 即拒绝启动；
//   - 库内写点（config.Save / ops 快照 / 黑名单 LKG）：dir 来自 DataDir()，
//     同上命中；单测注入 t.TempDir() 时不等 env → 放行；
//   - 显式传目录的调用方（如备份恢复）：语义同第二条。
func CheckDataDir(dir string) error {
	// P1-3（2026-11-26）：先看归属标记 <dir>/.moo-owner。这一条独立于环境变量
	// ——即使 MOO_DATA 是显式给的，只要目录已被别的应用（或别的 Moo 变体）
	// 认领，就不能写。
	if err := CheckDataDirOwner(dir); err != nil {
		return err
	}
	if os.Getenv("MOO_DATA") != "" || os.Getenv("MOO_ALLOW_FOREIGN_DATA") == "1" {
		return nil
	}
	v := strings.TrimSpace(os.Getenv("TRIM_PKGVAR"))
	if v == "" {
		return nil
	}
	clean := filepath.Clean(v)
	if filepath.Clean(dir) != clean {
		return nil // 与继承的 TRIM_PKGVAR 无关（临时目录 / 显式目录）
	}
	// 0.6.574：目录名与**本二进制**的 appname 比对（原来硬编码 "moo"，moo-dev
	// 复用同一份代码时会被自己锁死）。appname 来自 MOO_APPNAME / 构建注入，
	// 不取 TRIM_APPNAME —— 后者会被别的应用 shell 继承，反而把别人的目录当成自己家。
	if app := AppName(); filepath.Base(clean) != app {
		return fmt.Errorf("数据目录 %q 看起来不是本应用的（目录名 %q ≠ 应用名 %q）；拒绝写入，如确需使用请显式设置 MOO_DATA 或 MOO_ALLOW_FOREIGN_DATA=1", clean, filepath.Base(clean), app)
	}
	return nil
}

// SocketPath 按优先级解析统一网关 socket 路径：MOO_SOCKET > TRIM_APPDEST/app.sock > ./app.sock。
func SocketPath() string {
	if s := os.Getenv("MOO_SOCKET"); s != "" {
		return s
	}
	if d := os.Getenv("TRIM_APPDEST"); d != "" {
		return filepath.Join(d, "app.sock")
	}
	return "app.sock"
}
