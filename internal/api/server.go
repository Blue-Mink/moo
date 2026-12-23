// Package api 提供 Moo 的 HTTP API 与前端静态服务。
// 路由契约镜像 New Store 前端 src/api/client.ts（前端原样复用）。
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"moo/internal/attribution"
	"moo/internal/config"
	"moo/internal/lang"
	"moo/internal/netguard"
	"moo/internal/official"
	"moo/internal/operation"
	"moo/internal/pipeline"
	"moo/internal/platform"
	"moo/internal/source"
	"moo/internal/sysupdate"
	"moo/internal/task"
)

// GatewayPrefix 是统一网关声明的前缀（请求进来时携带，需剥离后路由）。
const GatewayPrefix = "/app/moo"

// Server 聚合 Moo 各组件。
type Server struct {
	Version   string
	StartedAt time.Time // 服务启动时刻（关于页运行时长用）
	Cfg       *config.Config
	// cfgPtr 保存运行期生效配置（备份恢复热替换的唯一写点）。
	// 运行期读一律走 s.cfg()：旧实现 `*s.Cfg = newCfg` 整结构体写入与无锁
	// 读者构成数据竞争，改成原子指针交换后读写均无锁且一致。
	// Cfg 保留为构造期 / 测试注入的只读回退（cfgPtr 为空时生效）。
	cfgPtr atomic.Pointer[config.Config]
	Src    *source.Manager
	Tasks  *task.Manager
	Ops    *operation.Queue
	// 0.6.618：应用分享海报的二维码缓存（text+size → PNG），见 share.go。
	shareQR shareQRCache
	// 0.6.622：分享海报暂存（上传 PNG → 真实图片 URL，供手机长按保存）。
	sharePoster sharePosterCache
	// BlacklistLKGPath 下架黑名单的 last-known-good 落盘路径（空 = <data>/blacklist_last.json）。
	// 只为单测注入临时目录；生产恒为空。
	BlacklistLKGPath string
	// opFinalized 记录已执行过终态副作用（目录失效 / 本机安装计数）的操作 ID：
	// 断线续传后可能有多个 SSE 连接跟随同一操作，副作用必须幂等（SSE_RESUME）。
	opFinalized sync.Map
	Pipe        *pipeline.Pipeline
	// Attr 安装账本（2026-12-11）：同名应用归属的确定性证据；nil = 无账本。
	Attr *attribution.Ledger
	// InstalledMeta 已装包归属事实（2026-12-14）：manifest 作者信息落盘，归属优先采信。
	InstalledMeta *attribution.InstalledMeta
	// 0.6.617：下载目录可写性探测缓存（60s）。避免设置页每次 GET 都摸磁盘。
	dlProbeMu  sync.Mutex
	dlProbeAt  time.Time
	dlProbeDir string
	dlProbeOK  bool
	dlProbeErr string
	WebFS      fs.FS
	Mirrors    *mirrorMonitor
	Panel      *Panel
	// SysUpdate fnOS 系统更新采集（只提示不安装，12h 缓存）
	SysUpdate *sysupdate.Collector
	// GHStats GitHub Release 资产下载量同步（第三方源目录不统计下载量的补数通道）
	GHStats *source.GHStats
	// Forks GitHub 仓库 fork 关系查询（0.6.326c 溯源补强：识别「整仓 fork 式
	// 搬运」——包在本源仓库里但本源仓库本身是别人搬运仓的 fork）。
	Forks *source.GHForks
	// AddProbes 上游仓「添加为源」可加性探测器（0.6.326e：上游仓没发索引时
	// 前端不再给死按钮）。只读探测结果，未知即入队后台补齐。
	AddProbes *source.AddProbe
	// Official 官方应用中心 OAuth 管理器（合并自主线：token 持久化 + 自动刷新）
	Official *official.Manager
	// OfficialStore 官方 OAuth 目录缓存（10min TTL）。0.6.253 起由
	// WireOfficialOAuth / panelApp / officialRoutes 共享同一实例。
	OfficialStore *officialStore

	// 0.6.379：发现页推荐位清单缓存（远程 recommend_list，10min TTL +
	// last-known-good）。recoURL 记录缓存所属地址，改设置即失效重拉。
	recoMu      sync.Mutex
	recoEntries []recommendEntry
	recoAt      time.Time
	recoLoaded  bool
	recoURL     string
	// 0.6.380：后台单飞刷新标志（TTL 过期不再阻塞请求路径，见 recommend_list.go）。
	recoRefreshing bool

	// 0.6.384：关于页远程清单缓存（changelog.md / docs.md / devdocs.md，
	// 10min TTL + last-known-good + 失败退避，见 about_lists.go）。
	aboutMu         sync.Mutex
	aboutSnap       aboutSnapshot
	aboutAt         time.Time
	aboutLoaded     bool
	aboutURL        string
	aboutRefreshing bool

	iconStoreOnce sync.Once
	iconStoreV    *iconStore // 图标两级缓存（内存 1h，容量 env MOO_ICON_MEM_MAX 默认 256/0=禁用 + 磁盘 7 天 + 负缓存 30min）

	readmeStoreOnce sync.Once
	readmeStoreV    *readmeStore // README 两级缓存（内存 1h + 磁盘 7 天 + 负缓存 30min）

	detailStoreOnce sync.Once
	detailStoreV    *detailStore // 应用详情两级缓存（0.6.312 B3/F8：changelog 全文/releases 明细，内存 1h + 磁盘 7 天）

	// 0.6.686 后续批次（P1-3）：CSP 违规上报收集 + frame-src 动态精确 origin 记录。
	cspReporter
	cspFrameMu    sync.Mutex
	cspFrameExtra map[string]struct{}

	autoRefreshMu sync.Mutex // 自动源刷新协程互斥（防 main 重复启动）

	// 0.6.335 C2：detail-store 逐源日志按 60s 窗口聚合（原每源一行，
	// 一轮目录重建 ~90-115 行，占日志 57%）。
	detailSinkMu      sync.Mutex
	detailSinkApps    int
	detailSinkSources int
	detailSinkTimer   *time.Timer

	// 刷新 single-flight（0.6.312 B1/F4）：后台刷新轮与手动「检查更新」
	// 互斥——同一时刻最多一轮 157 源全量刷新（双轮并发=峰值 CPU 最差形态）。
	refreshInflight atomic.Bool

	// 目录缓存：buildCatalog 每次要 ListInstalled daemon RPC + 1700+ 条目
	// 合并/模糊匹配（O(n²) 热点修复前实测 50-287ms）——列表轮询与详情点击
	// 都走它，不缓存则每次打开详情对话框都有可感知的骨架屏闪烁。
	// 0.6.313 B4：默认 TTL 5s → 60s（事件驱动失效：写操作/官方 OAuth
	// 授权走 invalidateCatalog，env MOO_CATALOG_TTL 可回落 5s）+ F11
	// 重建移出锁（singleflight + SWR：过期立即给旧数据+后台重建；
	// 刚失效 catalogData=nil 时同步重建保安装/更新反馈即时）。
	catalogMu   sync.Mutex
	catalogData []AppInfo
	catalogAt   time.Time
	catalogTTL  time.Duration // 显式设置（测试用）；0 = 默认 60s（env MOO_CATALOG_TTL 可覆盖）
	// 0.6.313 B4/F11：锁外重建 singleflight（原子标志 + done channel，
	// 无第三方库）。catalogBuilding=true 表示重建进行中；重建完成时
	// catalogRebuildDone 被 close（并发调用方等它，等待上限
	// catalogRebuildWait，超时也返回旧数据不阻塞请求）。
	catalogBuilding    bool
	catalogRebuildDone chan struct{}
	// 0.6.686：ListInstalled 最近一次成功快照（buildCatalog 超时/失败回退；
	// 由 catalogInstalledMu 保护，仅存只读副本）。
	catalogInstalledMu       sync.Mutex
	catalogInstalledSnapshot []platform.InstalledApp
	// 单测缝（生产为空 → platform.ListInstalled）；见 catalogListInstalledFunc。
	catalogListInstalledFn catalogListInstalledFunc
	// 0.6.313 B4：生效 TTL 记忆化（env 只解析一次；catalogTTL>0 时优先）。
	catalogTTLMemo time.Duration
	// 0.6.326z：源重合率缓存（源名 → 信号），与目录同生命周期——目录重建
	// （buildCatalog/finishCatalogRebuild）时一次性重算并原子交换，
	// invalidateCatalog 一并置 nil。GET /api/sources 只读它，不额外触发重算
	//（目录未构建时字段留空，不阻塞、不报错）。计算逻辑见 overlap_326z.go。
	catalogOverlap map[string]SourceOverlap

	// 0.6.313 B4：GET /api/apps body 缓存——只缓存**无 source 参数**的
	// 全量响应（前端 fetchApps 唯一热路径，不带 query 参数）marshal 后的
	// 字节 + 预计算 ETag（md5 在重建时算一次，不再每请求对 ~600KB 重算）。
	// 有 source 参数的请求不走本缓存（罕见路径：cachedCatalogCopy 重过滤
	// + 重 marshal，不读写这两个字段）。失效与目录缓存同一钩子：
	// invalidateCatalog 一并清空（陈旧 ≤ TTL，风险面与目录缓存相同）。
	// catalogBody 字节序列只读共享（多请求并发读，永不修改）。
	catalogBodyMu   sync.Mutex
	catalogBody     []byte
	catalogBodyETag string
	// 0.6.326z5 R1：目录代际号。任何「换入新目录切片」的路径
	//（invalidateCatalog / finishCatalogRebuild）都在 catalogBodyMu 下自增它，
	// 并同时作废已缓存的 body。cachedAppsBody 在**锁外** marshal（持锁时间
	// 只覆盖取/存字节），落盘前复核代际未变——否则 marshal 期间目录被后台
	// 重建换掉的旧代响应体会被无条件写入并长期驻留（源启用瞬间的漏卡
	// 症状，旧实现里没有后续失效事件能清掉它）。
	catalogBodyGen uint64
	// appsBodyHook 是单测缝（生产恒 nil）：在 cachedAppsBody 取出目录快照
	// 之后、落盘之前调用一次，供单测确定性地制造「marshal 期间目录前进」
	// 的交错，证明代际校验生效。生产路径不设置该字段。
	appsBodyHook func()

	selfUpdOnce sync.Once
	selfUpd     *selfUpdateProbe // 官方 release 探测缓存（自更新）

	// UI 活性门控（0.6.312 B3/F6）：最近一次**真实 UI** 请求时间戳（unix 秒）。
	// 0.6.686 / issue #39：只有 Moo 页面自身（静态入口 / 资源）与前端可见页
	// 心跳（POST /api/ui/activity）算 UI 活性；/api/status、/api/apps 等
	// 后台探针/Moo Mate/看门狗请求不再触活（旧实现任意 HTTP 请求都 touch，
	// 导致外部轮询把「无人打开页面」误判为活跃，预热与探测整夜不停）。
	// 无 UI 访问 >30min 时「展示性」后台轮次降级：图标/readme 预热跳过、
	// GHStats 30→360min、镜像探针 5min→6h；核心轮次（源刷新/自监控/
	// 备份/日志轮转）不受影响。UI 一访问立即恢复。
	lastUIRequest    atomic.Int64
	lastGHStatsRound atomic.Int64 // 上一轮 GHStats 完成时间（F6 降级判定）
	// 归还空闲堆内存串行化 + 空闲归还循环只启一次（见 store_routes.go / icon_store.go）。
	memReclaimMu    sync.Mutex
	idleReclaimOnce sync.Once
	lastProbeGh     atomic.Int64 // gh 组上次探测时间（F6）
	lastProbeDk     atomic.Int64 // dk 组上次探测时间（F6）

	// 2026-11-26 B-SRC-LISTSYNC：「源列表自动同步」的运行痕迹 + 失败退避。
	// 落盘路径由 main 注入（SetListSyncPath）；空 = 只存内存，
	// 单测与未接线场景不落盘（避免测试写进真实数据目录）。
	listSyncMu   sync.Mutex
	listSyncPath string
	listSync     listSyncState
	listSyncLoad bool // 是否已尝试载入（缺失/损坏也算已尝试）

	// 0.6.326 通知批次：通知健康态（**内存不落盘**——重启后重新计数，避免把
	// 陈旧的「连续失败」跨重启续算成一次假告警）。
	//   notifyChanFails：渠道名 → 连续失败状态（notify_channel_error 事件）
	//   officialBad/officialBadAt：官方源连接是否失效 + 上次告警时刻
	//     （official_session_expired 事件）
	notifyHealthMu  sync.Mutex
	notifyChanFails map[string]*chanFailState
	officialBad     bool
	officialBadAt   time.Time
}

// 0.6.312 B3/F6（客户端活性门控）阈值：
const (
	uiInactiveGate = 30 * time.Minute // 无真实 UI 访问超过 30 分钟 = 不活跃
	// issue #39 纯收益版：不活跃时不再保持分钟级后台轮询——降为 6h 一次
	// （活跃=页面打开时仍按用户配置间隔）。配合空闲轮次 512KB/256KB 小载荷探针，
	// 挂机日流量从数十 GB 降到几十 MB 量级；页面打开即恢复原精度原节奏。
	ghStatsIdleGap     = 6 * time.Hour // 不活跃时 GHStats 最多每 6h 一轮（活跃=30min tick）
	mirrorProbeIdleGap = 6 * time.Hour // 不活跃时镜像探针最多每 6h 一次（活跃=配置间隔）
)

// cfg 返回当前生效的配置指针；nil 接收者与未注入配置都返回 nil。
// 优先运行期热替换写入的 cfgPtr，否则回退构造期 / 测试注入的 Cfg。
// 所有运行期读配置都必须走它——直接读 s.Cfg 会在备份恢复热替换时竞争。
func (s *Server) cfg() *config.Config {
	if s == nil {
		return nil
	}
	if c := s.cfgPtr.Load(); c != nil {
		return c
	}
	return s.Cfg
}

// setCfg 原子替换运行期配置（备份恢复热替换的唯一写点）。
// 绝不整体改写 s.Cfg：那个字段是构造期快照，运行期只读。
func (s *Server) setCfg(c *config.Config) {
	if s == nil {
		return
	}
	s.cfgPtr.Store(c)
}

// touchUI 0.6.312 B3/F6：更新最近一次真实 UI 请求时间戳（原子写）。
func (s *Server) touchUI() {
	s.lastUIRequest.Store(time.Now().Unix())
}

// uiIdleFor 距最近一次真实 UI 请求是否已超过 d。
// 从未有请求时以进程启动时刻为基线——刚启动算活跃（保证冷启动首轮预热
// 照跑）；StartedAt 为零值（单测构造）按当前时刻算活跃。
func (s *Server) uiIdleFor(d time.Duration) bool {
	last := s.lastUIRequest.Load()
	if last == 0 {
		base := s.StartedAt
		if base.IsZero() {
			base = time.Now()
		}
		last = base.Unix()
	}
	return time.Since(time.Unix(last, 0)) > d
}

// uiInactive 0.6.312 B3/F6：距最近一次 UI 请求是否已超过 30 分钟。
func (s *Server) uiInactive() bool {
	return s.uiIdleFor(uiInactiveGate)
}

// ghStatsLastRound / probeGhLast / probeDkLast：F6 降级判定用，
// 从未跑过 = 视为已到期（返回足够旧的时间点）。
func (s *Server) ghStatsLastRound() time.Time {
	if v := s.lastGHStatsRound.Load(); v != 0 {
		return time.Unix(v, 0)
	}
	return time.Unix(0, 0)
}

func (s *Server) probeGhLast() time.Time {
	if v := s.lastProbeGh.Load(); v != 0 {
		return time.Unix(v, 0)
	}
	return time.Unix(0, 0)
}

func (s *Server) probeDkLast() time.Time {
	if v := s.lastProbeDk.Load(); v != 0 {
		return time.Unix(v, 0)
	}
	return time.Unix(0, 0)
}

// uiTouchRequest 判断请求是否来自真实页面访问（issue #39）。
// 只认页面入口与静态资源；/api/status、/api/apps 等接口（可能被 Moo Mate /
// 看门狗 / 外部脚本轮询）一律不算 UI 活性。前端页面可见期间用独立心跳
// POST /api/ui/activity 续期（handler 内 touchUI）。
func uiTouchRequest(r *http.Request) bool {
	if r == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	p := strings.TrimPrefix(r.URL.Path, GatewayPrefix)
	if p == "" {
		p = "/"
	}
	switch p {
	case "/", "/index.html", "/favicon.ico", "/manifest.webmanifest", "/site.webmanifest":
		return true
	}
	return strings.HasPrefix(p, "/assets/")
}

// withUITouch 0.6.312 B3/F6：最外层中间件——仅真实页面访问更新 UI 活性
// 时间戳（活性门控基线）。issue #39 后不再对任意 HTTP 请求 touch。
func withUITouch(s *Server, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if uiTouchRequest(r) {
			s.touchUI()
		}
		next.ServeHTTP(w, r)
	})
}

// User 是请求的用户上下文。
type User struct {
	Username string
	UserID   string
	IsAdmin  bool
	Trusted  bool // 是否来自可信通道（统一网关 socket）
}

// Handler 构造 HTTP handler。trust=true 时（unix socket 通道）
// 剥离 GatewayPrefix 并信任 X-Trim-* 身份头；TCP 通道忽略身份头。
func (s *Server) Handler(trust bool) http.Handler {
	mux := http.NewServeMux()

	// ---- 基础 ----
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"version": s.Version, "trusted": trusted(r)})
	})
	// /api/status：存活探针（Moo Mate / 外部看门狗 / 首页自检）。
	// 0.6.613：显式给出 ok + service——此前只有 version/platform，同一个转发
	// 端口上换成别的 JSON 服务也能被误判为「Moo 在跑」（FnDepot 8.48 同款坑）。
	mux.HandleFunc("GET /api/status", s.statusGet)
	// issue #39：页面可见心跳（仅刷新 UI 活性时间戳，不做其他副作用）。
	mux.HandleFunc("GET /api/ui/activity", s.uiActivityGet)
	// 0.6.686 后续批次 P1-3：CSP 违规上报（浏览器自动 POST，无需管理头）+ 统计（admin）。
	mux.HandleFunc("POST /api/csp-report", s.cspReportPost)
	mux.HandleFunc("GET /api/csp/reports", s.requireAdmin(s.cspReportsGet))
	// 0.6.686 后续批次 P1-4：aria2 受保护代理观测汇总（admin）。
	mux.HandleFunc("GET /api/aria2/stats", s.requireAdmin(s.aria2StatsGet))
	mux.HandleFunc("GET /api/about", s.aboutGet)
	mux.HandleFunc("GET /api/about/mem", s.aboutMemGet)
	// 0.6.384：关于页远程清单（更新日志 / 文档和技能 / 开发者文档）立即刷新。
	mux.HandleFunc("POST /api/about/lists/refresh", s.requireAdmin(s.aboutListsRefresh))

	// ---- 通知设置（0.6.120，形式对齐 fn-knock 事件中心）----
	mux.HandleFunc("GET /api/notify-settings", s.requireAdmin(s.notifySettingsGet))
	mux.HandleFunc("PUT /api/notify-settings", s.requireAdmin(s.notifySettingsPut))
	mux.HandleFunc("GET /api/notify-log", s.requireAdmin(s.notifyLogGet))
	mux.HandleFunc("POST /api/notify-log", s.requireAdmin(s.notifyLogPost))
	mux.HandleFunc("POST /api/notify-log/clear", s.requireAdmin(s.notifyLogClear))
	mux.HandleFunc("GET /api/notify-channels", s.requireAdmin(s.notifyChannelsGet))
	mux.HandleFunc("POST /api/notify-channels", s.requireAdmin(s.notifyChannelsPost))
	mux.HandleFunc("PUT /api/notify-channels/{id}", s.requireAdmin(s.notifyChannelPut))
	mux.HandleFunc("DELETE /api/notify-channels/{id}", s.requireAdmin(s.notifyChannelDelete))
	mux.HandleFunc("POST /api/notify-channels/{id}/test", s.requireAdmin(s.notifyChannelTest))
	mux.HandleFunc("POST /api/notify-channels/test", s.requireAdmin(s.notifyChannelTestDraft)) // 0.6.139 弹窗内测试（未保存草稿）
	mux.HandleFunc("POST /api/notify/welcome", s.requireAdmin(s.notifyWelcomeFire))            // 0.6.155 手动重发欢迎语
	mux.HandleFunc("POST /api/notify/fire", s.requireAdmin(s.notifyFire))                      // 0.6.170 手动触发任意事件（规则行门铃）
	mux.HandleFunc("GET /api/notify-view/{id}", s.notifyViewGet)                               // 0.6.144 通知详情页（卡片跳转）
	mux.HandleFunc("GET /api/daemon/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"available": platform.Available()})
	})

	// ---- 应用目录（合并安装状态） ----
	mux.HandleFunc("GET /api/installed-detail", s.requireTrusted(s.installedDetail))
	mux.HandleFunc("GET /api/apps", s.appsWithEtag)
	mux.HandleFunc("GET /api/apps/{key}", s.appDetail)
	// 0.6.618 应用分享：详情页海报里的二维码（纯图片，同 text+size 缓存）。
	mux.HandleFunc("GET /api/share/qr", s.shareQRGet)
	// 0.6.622：分享海报暂存——POST 上传 PNG 换真实图片 URL；GET 取图（无鉴权）。
	mux.HandleFunc("POST /api/share/poster", s.requireAdminNoCsrf(s.sharePosterPost))
	// 0.6.645：面板网关对「二进制 body 的 POST」一律 403，但 GET 正常；这里同时挂
	// PUT / PATCH，前端先试 PUT（多半能过闸），过不了再退回本地 blob 下载。
	mux.HandleFunc("PUT /api/share/poster", s.requireAdminNoCsrf(s.sharePosterPost))
	mux.HandleFunc("PATCH /api/share/poster", s.requireAdminNoCsrf(s.sharePosterPost))
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)
	// 0.6.625：前端保存/复制能力与结果上报（只写日志，便于定位手机 WebView 行为）。
	mux.HandleFunc("POST /api/share/diag", s.shareDiag)
	// 图标集版本戳（前端 SW 用：源同步时间变化 ⇒ 图标缓存换版）。
	// 几百字节的小 JSON，必须 no-store——SW 每次激活都取，缓存了会卡在旧版本。
	mux.HandleFunc("GET /api/icons/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"v": s.lastCheckStamp()})
	})
	mux.HandleFunc("GET /api/recommended", s.recommended)
	// 0.6.379：清缓存立刻重拉推荐清单（admin）——改完远程清单点此即时生效。
	mux.HandleFunc("POST /api/recommended/refresh", s.requireAdmin(s.recommendedRefresh))
	// 去重三档计数（0.6.312 B2，首页胶囊预览）
	mux.HandleFunc("GET /api/dedup", s.dedupSummary)
	mux.HandleFunc("POST /api/check", s.requireAdmin(s.checkUpdates))
	mux.HandleFunc("POST /api/apps/reload", s.requireAdmin(s.reloadSSE))
	mux.HandleFunc("GET /api/store-update", s.storeUpdateInfo)
	mux.HandleFunc("POST /api/store-update", s.requireAdmin(s.storeUpdateSSE))

	// ---- 应用源 ----
	// 0.6.198 公开：搜索框贴源链接用的「归一化 key → 源名」map（不含原始 URL）
	mux.HandleFunc("GET /api/search/source-keys", s.searchSourceKeys)
	mux.HandleFunc("GET /api/sources", s.requireAdmin(s.listSources))
	mux.HandleFunc("POST /api/sources", s.requireAdmin(s.addSource))
	mux.HandleFunc("POST /api/sources/batch", s.requireAdmin(s.batchSources))
	mux.HandleFunc("POST /api/sources/reorder", s.requireAdmin(s.reorderSources))
	mux.HandleFunc("POST /api/sources/sync-list", s.requireAdmin(s.syncList))
	mux.HandleFunc("POST /api/sources/restore-defaults", s.requireAdmin(s.restoreDefaults)) // 0.6.172 一键恢复默认源列表（含去重）
	mux.HandleFunc("POST /api/sources/delete-defaults", s.requireAdmin(s.deleteDefaults))   // 0.6.318 一键删除历史默认社区源（新官源 21 条由「恢复源」找回）
	mux.HandleFunc("POST /api/sources/{id}/sync", s.requireAdmin(s.syncSource))
	mux.HandleFunc("POST /api/sources/sync-all", s.requireAdmin(s.syncAllSources)) // 0.6.171 一键刷新所有源
	mux.HandleFunc("POST /api/sources/{id}/toggle", s.requireAdmin(s.toggleSource))
	mux.HandleFunc("POST /api/sources/{id}/rename", s.requireAdmin(s.renameSource))
	mux.HandleFunc("POST /api/sources/{id}/favorite", s.requireAdmin(s.favoriteSource))
	mux.HandleFunc("DELETE /api/sources/{id}", s.requireAdmin(s.removeSource))

	// ---- 每应用操作（SSE） ----
	mux.HandleFunc("GET /api/apps/{key}/wizard", s.appWizard)
	mux.HandleFunc("POST /api/apps/{key}/install", s.requireAdmin(s.appInstallSSE))
	// 0.6.587：真取消（此前前端「取消」只断 SSE，后台操作仍在跑）。
	mux.HandleFunc("POST /api/ops/{id}/cancel", s.requireAdmin(s.opCancel))
	mux.HandleFunc("POST /api/apps/{key}/stage", s.requireAdmin(s.appStageSSE))
	// fnOS 系统更新（只提示不安装）：读缓存 / 强制刷新
	mux.HandleFunc("GET /api/sysupdate", s.requireAdmin(s.sysUpdateStatus))
	mux.HandleFunc("POST /api/sysupdate/check", s.requireAdmin(s.sysUpdateCheck))
	mux.HandleFunc("POST /api/apps/{key}/update", s.requireAdmin(s.appUpdateSSE))
	mux.HandleFunc("POST /api/apps/{key}/uninstall", s.requireAdmin(s.appUninstallSSE))
	// 0.6.685：卸载弹窗的只读依赖提醒（fail-open，不改变运行态）。
	mux.HandleFunc("GET /api/apps/{key}/uninstall-impact", s.requireAdmin(s.appUninstallImpact))
	mux.HandleFunc("POST /api/apps/{key}/download-task", s.requireAdmin(s.appDownloadTaskSSE))
	mux.HandleFunc("POST /api/apps/{key}/task/pause", s.requireAdmin(s.appTaskPause))
	mux.HandleFunc("POST /api/apps/{key}/task/resume", s.requireAdmin(s.appTaskResume))
	mux.HandleFunc("PUT /api/apps/{key}/ignore-update", s.requireAdmin(s.ignoreUpdate))
	mux.HandleFunc("DELETE /api/apps/{key}/ignore-update", s.requireAdmin(s.ignoreUpdate))
	// 0.6.326 应用溯源批次：应用级「禁用」（展示层屏蔽，已装卡仍可恢复）。
	mux.HandleFunc("PUT /api/apps/{key}/hide", s.requireAdmin(s.hideApp))
	mux.HandleFunc("DELETE /api/apps/{key}/hide", s.requireAdmin(s.hideApp))
	mux.HandleFunc("POST /api/apps/{key}/start", s.requireAdmin(s.appStart))
	mux.HandleFunc("POST /api/apps/{key}/stop", s.requireAdmin(s.appStop))
	mux.HandleFunc("GET /api/apps/{key}/panel-detail", s.requireAdmin(s.appPanelDetail))
	mux.HandleFunc("GET /api/apps/{key}/asset", s.appAsset)
	// 0.6.328 安全审计 W2：诊断接口此前公开读日志尾，现挂管理员门（requireAdmin），
	// 与「上报失败」流程一致（该流程本就是管理员安装失败后触发）。
	mux.HandleFunc("GET /api/apps/{key}/diagnostic", s.requireAdmin(s.appDiagnostic))

	// ---- 设置 / 加速源（M3/M4 逐步充实） ----
	// 应用收藏（列表/详情星标切换；发现页收藏列表）
	mux.HandleFunc("GET /api/favorites", s.requireAdmin(s.favoritesList))
	mux.HandleFunc("POST /api/favorites", s.requireAdmin(s.favoriteToggle))

	// 0.6.549：允许自动停用弹窗的「应用 → 依赖的运行时」映射（反查 daemon stop/check，缓存 10 分钟）。
	mux.HandleFunc("GET /api/auto-update/dep-map", s.requireAdmin(s.autoUpdateDepMap))
	// P1-2：上次自更新的对账结果（submitted 不进结果；confirmed/failed/unknown 可查）。
	mux.HandleFunc("GET /api/self-update/last", s.requireAdmin(s.lastSelfUpdate))
	// P1-1：需人工处理的应用清单（wizard / blocked / unknown 负缓存聚合）。
	mux.HandleFunc("GET /api/updates/manual", s.requireAdmin(s.listManualUpdates))
	mux.HandleFunc("GET /api/settings", s.requireAdmin(s.getSettings))
	mux.HandleFunc("PUT /api/settings", s.requireAdmin(s.putSettings))
	// 0.6.354：Moo Mate 读取 Moo 的 GitHub token（伴侣专用，见 mate.go）
	mux.HandleFunc("GET /api/mate/github-token", s.requireAdmin(s.mateGithubToken))
	mux.HandleFunc("GET /api/mate/mirrors", s.requireAdmin(s.mateMirrors))
	mux.HandleFunc("POST /api/settings/proxy-test", s.requireAdmin(s.proxyTestHandler))
	mux.HandleFunc("GET /api/backups", s.requireAdmin(s.getBackups))
	mux.HandleFunc("GET /api/logs", s.requireAdmin(s.getLogs))              // 0.6.249 设置页「日志」在线查看
	mux.HandleFunc("POST /api/logs/cleanup", s.requireAdmin(s.cleanupLogs)) // 0.6.500 按天保留/全部清空
	mux.HandleFunc("POST /api/backups", s.requireAdmin(s.createBackup))
	mux.HandleFunc("DELETE /api/backups/{name}", s.requireAdmin(s.deleteBackup))
	mux.HandleFunc("POST /api/backups/clean", s.requireAdmin(s.cleanCacheHandler))
	mux.HandleFunc("GET /api/backups/{name}/download", s.requireAdmin(s.downloadBackup))
	mux.HandleFunc("POST /api/backups/{name}/restore", s.requireAdmin(s.restoreBackup))
	mux.HandleFunc("GET /api/settings/download-dirs", s.requireAdmin(s.downloadDirOptions))
	mux.HandleFunc("GET /api/settings/download-dirs/browse", s.requireAdmin(s.browseDownloadDirs))
	mux.HandleFunc("GET /api/fs/browse", s.requireAdmin(s.fsBrowse))
	mux.HandleFunc("POST /api/fs/mkdir", s.requireAdmin(s.fsMkdir))
	// 0.6.325 安全加固 R3：两个镜像健康端点由 requireAdmin 守卫（此前无鉴权）。
	// 前端调用点仅管理员设置页（GitHub/Docker 测速按钮与自动加载）；
	// GET 版 requireAdmin 只校验 Trusted+IsAdmin，不要求 X-Moo-Admin 头。
	mux.HandleFunc("GET /api/mirrors/health", s.requireAdmin(s.mirrorHealth))
	mux.HandleFunc("GET /api/mirrors/docker/health", s.requireAdmin(s.dockerMirrorHealth))
	// 0.6.574（复核 F1）：数据目录守卫的自监控出口（Save 失败计数 / 生效目录 / 归属标记）。
	mux.HandleFunc("GET /api/datadir-health", s.requireAdmin(s.datadirHealth))
	mux.HandleFunc("POST /api/mirrors/check", s.requireAdmin(s.mirrorsCheck))
	// 0.6.512 清单目录化：加速源清单改读 lists/（同步 / 恢复 / 本机删除默认源）
	mux.HandleFunc("POST /api/mirrors/sync", s.requireAdmin(s.mirrorsSync))
	mux.HandleFunc("POST /api/mirrors/restore", s.requireAdmin(s.mirrorsRestore))
	mux.HandleFunc("POST /api/mirrors/hidden", s.requireAdmin(s.mirrorsHidden))
	// 0.6.269 Docker 优选接入：把选中的镜像写入系统 daemon.json 并重启（可回滚）
	mux.HandleFunc("GET /api/settings/docker-mirror/status", s.requireAdmin(s.dockerMirrorStatus))
	mux.HandleFunc("POST /api/settings/docker-mirror/apply", s.requireAdmin(s.dockerMirrorApply))

	// 0.6.255：/api/panel/test 已移除（面板账号随设置卡片一并下线；
	// 授权时的临时账号校验由 /api/official/authorize-headless 承担）。

	// ---- 官方应用中心（OAuth 连接 + 商店列表/搜索/详情；合并自主线 moo-w）----
	if s.Official != nil {
		s.officialRoutes(mux, s.officialStoreV())
	}

	// ---- FPK 下载缓存 ----
	mux.HandleFunc("GET /api/fpk-downloads", s.requireAdmin(s.listDownloads))
	mux.HandleFunc("DELETE /api/fpk-downloads/{name}", s.requireAdmin(s.removeDownload))
	mux.HandleFunc("POST /api/fpk-downloads/upload", s.requireAdmin(s.uploadFpkDownload))
	mux.HandleFunc("POST /api/fpk-downloads/batch-delete", s.requireAdmin(s.batchRemoveDownloads))
	mux.HandleFunc("POST /api/fpk-downloads/{name}/install", s.requireAdmin(s.installDownloadSSE))
	mux.HandleFunc("POST /api/fpk-downloads/install-path", s.requireAdmin(s.installPathSSE))
	// 0.6.651：本地/缓存 FPK 安装前的签名预检（未签名/自检无效时前端先确认）
	mux.HandleFunc("POST /api/fpk-downloads/signature", s.requireAdmin(s.fpkSignature))
	mux.HandleFunc("GET /api/fpk-downloads/{name}/wizard", s.requireAdmin(s.fpkDownloadWizard))

	// ---- KSpeeder 独立应用（0.6.524：下载改读 lists/kspeeder.txt 远端清单）----
	mux.HandleFunc("GET /api/kspeeder/latest", s.requireAdmin(s.ksDownloadInfo))
	mux.HandleFunc("POST /api/kspeeder/install", s.requireAdmin(s.kspeederInstallSSE))

	// ---- 任务与操作 ----
	mux.HandleFunc("GET /api/tasks", s.requireTrusted(s.listTasks))
	mux.HandleFunc("DELETE /api/tasks/{id}", s.requireAdmin(s.removeTask))
	mux.HandleFunc("GET /api/operations", s.requireTrusted(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"current": s.Ops.Current(), "history": s.Ops.History()})
	}))
	// SSE_RESUME：按 id 跟随已有操作（断线续传；仅面板网关，回环调试端口不可读）。
	mux.HandleFunc("GET /api/operations/{id}/events", s.requireTrusted(s.followOperationSSE))
	// P0-1：按 id 查单条操作状态（JSON，终态轮询兜底；终态时幂等结算副作用）。
	mux.HandleFunc("GET /api/operations/{id}", s.requireTrusted(s.getOperationJSON))
	mux.HandleFunc("GET /api/installed", s.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		list, err := platform.ListInstalled(r.Context())
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, list)
	}))

	var core http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet {
			// 0.6.343：补时间戳——此前这行没有时间前缀，日志页时间列只能显示占位，
			// 与 moo.log 其它行（YYYY/MM/DD HH:MM:SS.μs）格式不一致。
			fmt.Fprintf(os.Stderr, "%s [api] %s %s (remote=%s)\n",
				time.Now().Format("2006/01/02 15:04:05.000000"), r.Method, r.URL.Path, r.RemoteAddr)
		}
		mux.ServeHTTP(w, r)
	})

	// JSON 透明 gzip（/api/apps 1.5MB→257KB；SSE/二进制直通）
	core = withGzip(core)

	// 静态前端：/ 与 /app/moo/ 下均提供 SPA（非 /api 路径回退 index.html）
	core = s.withStatic(core, trust)

	// 目录语言跟随（0.6.269）：最外层注入，所有下游 handler 的 r.Context()
	// 都能取到语言（显式配置 > Accept-Language > 默认 zh-CN）。
	core = s.langMiddleware(core)

	// 0.6.312 B3/F6：最外层记录 UI 活性（所有请求，含静态资源）
	if trust {
		return s.withSecurityHeaders(withUITouch(s, http.StripPrefix(GatewayPrefix, withUser(true, core))))
	}
	return s.withSecurityHeaders(withUITouch(s, withUser(false, core)))
}

// 0.6.686 后续批次（P1-3）：完整 CSP 组装见 csp_policy.go（script-src 内联哈希
// 由 tools/gen_csp_hash.py 构建期生成、frame-src 动态精确 origin、report-uri
// 按请求前缀拼）。默认仍以 Report-Only 下发完整策略；MOO_CSP_ENFORCE=1 时切强制。
//
// withSecurityHeaders（2026-12-21 M-2 最小安全头）：所有响应统一防 MIME 嗅探、
// 不泄漏 Referer、限制可嵌入本应用的来源（同源网关 = 'self'）；资产响应的
// SVG sandbox CSP 以额外 CSP 头叠加（浏览器按交集执行）。
func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = cspPrefixedRequest(r) // 把网关前缀带进 context 供内层 handler 展示 report_endpoint
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		if s.cspEnforceEnabled() {
			h.Set("Content-Security-Policy", s.cspPolicy(r))
		} else {
			h.Set("Content-Security-Policy", "frame-ancestors 'self'")
			h.Set("Content-Security-Policy-Report-Only", s.cspPolicy(r))
		}
		next.ServeHTTP(w, r)
	})
}

// ---- 身份中间件 ----

// withUser 从（可信通道的）请求头中提取用户上下文放入 context。
func withUser(trust bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := User{Trusted: trust}
		if trust {
			u.Username = r.Header.Get("X-Trim-Username")
			u.UserID = r.Header.Get("X-Trim-Userid")
			u.IsAdmin = r.Header.Get("X-Trim-Isadmin") == "true"
		}
		r = r.WithContext(withUserCtx(r.Context(), u))
		next.ServeHTTP(w, r)
	})
}

// requireAdmin 要求请求来自可信通道（统一网关 socket）且用户为管理员。
// TCP 调试通道恒被拒绝（X-Trim-* 在不可信通道上被忽略）。
// requireTrusted（0.6.686 后续批次 L-1）：任务/操作历史/装机详情等运行元数据
// 只允许面板统一网关（已认证用户）访问；回环 TCP 调试通道（非网关）直接 403，
// 避免本机任意进程免认证枚举运行态。
func (s *Server) requireTrusted(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFrom(r.Context())
		if !u.Trusted {
			writeErr(w, http.StatusForbidden, errors.New("该接口仅在面板网关入口可用"))
			return
		}
		next(w, r)
	}
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFrom(r.Context())
		if !u.Trusted {
			writeErr(w, http.StatusForbidden, errors.New("该操作需通过面板网关入口（管理员身份）"))
			return
		}
		if !u.IsAdmin {
			writeErr(w, http.StatusForbidden, errors.New("需要管理员权限（当前用户: "+orAnon(u.Username)+"）"))
			return
		}
		// 0.6.207-panel D2（CSRF 纵深防御）：非 GET 变更请求必须携带 X-Moo-Admin
		// 自定义头。跨站 simple 请求（表单 POST / no-cors fetch）无法附加自定义头
		//（需 CORS 预检，而网关无 CORS 头 → 浏览器直接拦截），即使平台网关不校验
		// Origin，CSRF 也在应用层被封死。只读 GET 豁免（与前端 apiFetch 契约一致）。
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions &&
			r.Header.Get("X-Moo-Admin") == "" {
			writeErr(w, http.StatusBadRequest, errors.New("缺少请求校验头（X-Moo-Admin），请刷新 Moo 页面后重试"))
			return
		}
		next(w, r)
	}
}

// requireAdminNoCsrf 与 requireAdmin 相同，但豁免 X-Moo-Admin 自定义头校验。
// 0.6.641：真机实证「海报上传」在手机 App 内经面板网关时收到网关 403，而同样
// POST 的 /api/share/diag（不带自定义头）能通过 —— 怀疑网关会拦带自定义头的请求。
// 该端点仅暂存一张图片，CSRF 即使成功也只会给对方塞一张图，无需该纵深防御。
func (s *Server) requireAdminNoCsrf(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFrom(r.Context())
		if !u.Trusted {
			writeErr(w, http.StatusForbidden, errors.New("该操作需通过面板网关入口（管理员身份）"))
			return
		}
		if !u.IsAdmin {
			writeErr(w, http.StatusForbidden, errors.New("需要管理员权限（当前用户: "+orAnon(u.Username)+"）"))
			return
		}
		next(w, r)
	}
}

func orAnon(name string) string {
	if name == "" {
		return "未知用户"
	}
	return name
}

// langMiddleware（0.6.269，M4 语言跟随）：请求上下文注入目录语言——
// 显式配置 catalog_language（非 auto）优先，否则跟随请求 Accept-Language。
// 后台协程（无请求上下文）走 bgLang()：配置值或 zh-CN 默认。
func (s *Server) langMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(lang.WithContext(r.Context(), s.langForRequest(r))))
	})
}

// langForRequest 解析单请求的目录语言（显式配置 > Accept-Language > 默认）。
func (s *Server) langForRequest(r *http.Request) string {
	if v := s.cfg().CatalogLanguage; v != "" && v != "auto" && lang.Supported[v] {
		return v
	}
	return lang.FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// bgLang 后台协程的目录语言（无请求上下文）。
func (s *Server) bgLang() string {
	if v := s.cfg().CatalogLanguage; v != "" && v != "auto" && lang.Supported[v] {
		return v
	}
	return lang.Default
}

// SetupNetguard 注册可信 Origin 重建器（启动时调用，30s TTL）：仅管理员
// 显式配置的完整地址（scheme+host+port）进白名单——应用源、自建 GitHub/
// Docker 镜像、源列表/推荐/关于清单、自更新基址。不放宽到整台主机：
// 其它端口/协议/重定向目标仍被严格拒绝（2026-12-21 安全加固，替换旧的
// host 级豁免表）。
func (s *Server) SetupNetguard() {
	netguard.SetTrustedOrigins(func() []netguard.Origin {
		var out []netguard.Origin
		add := func(raw string) {
			if o, ok := netguard.ParseOrigin(raw); ok {
				out = append(out, o)
			}
		}
		for _, sr := range s.cfg().Sources {
			add(sr.URL)
		}
		for _, u := range s.cfg().GitHubCustomMirrors() {
			add(u)
		}
		for _, u := range s.cfg().DockerCustomMirrors() {
			add(u)
		}
		add(s.cfg().SourceListURL)
		add(s.cfg().ListBaseURL)
		add(s.cfg().RecommendListURL)
		add(s.cfg().AboutListsURL)
		add(s.cfg().SelfUpdateBase)
		return out
	})
}

// withStatic 为非 API 路径提供 embed 的前端（SPA 回退）。
// gateway=true（统一网关通道）时，根路径 /app/moo（无尾斜杠）301 到 /app/moo/：
// 否则浏览器把 /app/moo 当文件名，相对资源 ./assets/… 会解析到 /app/assets/…（404 空白页）。
func (s *Server) withStatic(next http.Handler, gateway bool) http.Handler {
	if s.WebFS == nil {
		return next
	}
	sub, err := fs.Sub(s.WebFS, "dist")
	if err != nil {
		return next
	}
	fileServer := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if gateway && r.URL.Path == "" {
			http.Redirect(w, r, GatewayPrefix+"/", http.StatusMovedPermanently)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		// 缓存策略：index.html 永远强制重新验证（每次升级都换新 bundle 引用，
		// 不设头时手机 WebView 会启发式缓存旧 index.html → 升级后仍是旧界面）；
		// assets/ 下文件名带内容哈希，可长期缓存。
		cacheCtl := "no-cache"
		if strings.HasPrefix(p, "assets/") {
			cacheCtl = "public, max-age=31536000, immutable"
		}
		if _, err := fs.Stat(sub, p); err == nil {
			w.Header().Set("Cache-Control", cacheCtl)
			fileServer.ServeHTTP(w, r)
			return
		}
		// SPA 回退
		r.URL.Path = "/"
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	})
}

// ---- 工具 ----

func dataDirOf(s *Server) string { return config.DataDir() }

func trusted(r *http.Request) bool {
	u, _ := userFrom(r.Context())
	return u.Trusted
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
}

// sseStart 初始化 SSE 响应并返回 flusher。
func sseStart(w http.ResponseWriter) http.Flusher {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	f, _ := w.(http.Flusher)
	if f != nil {
		f.Flush()
	}
	return f
}

// uiActivityGet GET /api/ui/activity：前端可见页心跳（issue #39）。
// 只刷新 UI 活性时间戳、不返回状态也不改配置，因此无需 X-Moo-Admin
// （手机 App 经网关时带自定义头的 POST 曾实测被网关 403；GET 更可靠）。
// 仍只认可信网关通道（直接 loopback 调试通道不计）。
func (s *Server) uiActivityGet(w http.ResponseWriter, r *http.Request) {
	if !trusted(r) {
		writeErr(w, http.StatusForbidden, errors.New("该操作需通过面板网关入口"))
		return
	}
	s.touchUI()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true})
}

// statusGet 返回存活探针（0.6.613：ok / service 便于区分「端口通但不是 Moo」）。
func (s *Server) statusGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "service": "moo", "version": s.Version, "platform": "fnos"})
}

// sseSend 发送一条 SSE data 事件。
func sseSend(w http.ResponseWriter, f http.Flusher, v any) {
	b, _ := json.Marshal(v)
	fmt.Fprintf(w, "data: %s\n\n", b)
	if f != nil {
		f.Flush()
	}
}
