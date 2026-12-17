package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"moo/internal/config"
	"moo/internal/netguard"
	"moo/internal/panel"
	"moo/internal/platform"
)

// OfficialSourceID 官方应用中心在目录/源列表中的标识。
const OfficialSourceID = "fnos-official"

// Panel 是官方应用中心直连组件（面板未配置时为 nil）。
// failBackoffBase 官方同步失败退避基值：30min→1h→2h（封顶），指数递增。
const failBackoffBase = 30 * time.Minute

type Panel struct {
	mu     sync.Mutex
	client *panel.Client
	// listApps = 官方目录抓取函数（client.AppList），抽成字段便于测试注入。
	// 0.6.253：WireOfficialOAuth 会包一层 —— OAuth 会话有效时走免登录通道。
	listApps func(ctx context.Context) ([]panel.PanelApp, error)
	// detailFn = 官方应用详情抓取函数（client.AppDetail），ensureBackfill 用。
	// 0.6.253：同样被 WireOfficialOAuth 包一层（OAuth 优先，回退面板）。
	detailFn func(ctx context.Context, appName, version string) (*panel.PanelDetail, error)
	apps     []AppInfo // 缓存
	appsAt   time.Time
	err      string

	// 0.6.252 失败退避：官方同步失败后，退避窗口内不再自动重试面板登录。
	// 背景：面板登录有限流（errno 131072），限流期每次 /api/apps 目录请求
	// 都触发一次登录尝试 = 给限流续命；手动同步（源页「立即检查」/
	// 「一键刷新」）走 AppsForce 绕过退避并重置计数。
	lastFailAt time.Time
	failCount  int

	iconCacheMu sync.Mutex
	iconCache   map[string]iconEntry

	// detailCache：官方应用 app/detail 缓存（desc/开发者/发布者/安装体积/截图）。
	// 面板 app/list 不带描述字段，列表简介靠后台逐条回填（ensureBackfill）。
	detailMu    sync.Mutex
	detailCache map[string]detailEntry
	backfilling bool
}

// detailEntry 区分"取过且有数据"与"取过但失败/为空"：失败条目下次回填时重试。
// 0.6.313 B4：at = 写入时刻（detailCacheTTL 过期当 miss，见 detailGet）。
type detailEntry struct {
	detail panel.PanelDetail
	ok     bool
	at     time.Time
}

type iconEntry struct {
	data  []byte
	ctype string
	at    time.Time
}

const iconCacheTTL = 24 * time.Hour

// detailCacheTTL 0.6.313 B4：官方详情缓存 TTL（照 iconCacheTTL 的 24h 风格）。
// 此前 detailCache 无 TTL 无上限只增不减（~388 官方应用 × 详情 1-3MB 常驻，
// 仅进程重启才清）；现在过期当 miss（触发重取）+ 写入时顺手清理过期条目。
const detailCacheTTL = 24 * time.Hour

// detailInstalledGrace 0.6.671：已装包记录（status != noinstall）在详情缓存里的
// 宽限停留；超过即弃用重取，避免面板侧卸载后官方卡仍显示社区包身份直到 24h。
const detailInstalledGrace = 3 * time.Minute

// NewPanel 从配置构造。
//
// 0.6.255：面板账号已从设置中彻底移除——Panel 始终构造（client 不带账号），
// 官方目录/详情只走 OAuth 令牌通道（WireOfficialOAuth 包装 listApps/detailFn）；
// 面板 WS 登录通道停用（client 无凭据时登录必然失败，仅作为旧部署的
// 死代码路径保留，便于回滚）。存量配置里的 panel_* 字段不再读取。
func NewPanel(cfg *config.Config) *Panel {
	// 安全兜底（2026-09-27 审核）：存量配置里 panel_base_url 若非本地
	// 回环（旧版未校验时可写入外网地址）——直接回退默认本地面板并记日志。
	base := cfg.PanelBaseURL
	if tb := strings.TrimSpace(base); tb != "" {
		if ub, err := url.Parse(tb); err != nil || !netguard.IsLoopback(ub.Hostname()) {
			log.Printf("面板地址 %s 非本地回环，安全策略回退默认 127.0.0.1:5666", tb)
			base = ""
		}
	}
	// 0.6.349：未显式配置时按本机网关端口自适应（issue moo#7：
	// 面板自定义端口后 5666 写死会打空）。
	if base == "" {
		base = panel.ResolveBaseCached("").URL
	}
	client := panel.NewClient(base, "", "")
	return &Panel{
		client:      client,
		listApps:    client.AppList,
		detailFn:    client.AppDetailAt,
		iconCache:   map[string]iconEntry{},
		detailCache: map[string]detailEntry{},
	}
}

// Enabled 面板 WS 通道是否可用（0.6.255 起恒 false：账号已移除）。
func (s *Panel) Enabled() bool { return s != nil && s.client != nil && s.client.Configured() }

// Alive 官方应用中心通道是否装配（0.6.255：官方源恒存在，连接状态由
// OAuth 会话决定；未授权时目录返回「未连接」错误并引导授权）。
func (s *Panel) Alive() bool { return s != nil }

// resetFailState 授权成功后调用：清除失败退避计数与错误提示，
// 使目录立即按新会话重试（避免 0.6.252 退避窗口压住授权后的首次拉取）。
func (p *Panel) resetFailState() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.lastFailAt = time.Time{}
	p.failCount = 0
	p.err = ""
	p.appsAt = time.Time{} // 强制下次请求重新拉取
	p.mu.Unlock()
}

// Client 返回底层面板客户端。
func (s *Panel) Client() *panel.Client {
	if s == nil {
		return nil
	}
	return s.client
}

// Apps 官方目录（30 分钟缓存；拉取失败保留旧缓存并记录错误）。
// 0.6.252：失败后退避窗口内不再自动重试（见 failBackoff）。
func (p *Panel) Apps(ctx context.Context) ([]AppInfo, string) {
	return p.doApps(ctx, false)
}

// AppsForce 手动同步路径（源页「立即检查」/「一键刷新所有源」）：绕过
// 失败退避窗口，成功后重置退避计数。
func (p *Panel) AppsForce(ctx context.Context) ([]AppInfo, string) {
	return p.doApps(ctx, true)
}

// failBackoff 当前失败退避时长：30min→1h→2h→2h…（调用方须持有 mu）。
func (p *Panel) failBackoff() time.Duration {
	if p.failCount <= 0 {
		return 0
	}
	n := p.failCount - 1
	if n > 2 {
		n = 2
	}
	return failBackoffBase << n
}

func (p *Panel) doApps(ctx context.Context, force bool) ([]AppInfo, string) {
	if p == nil {
		return nil, ""
	}
	p.mu.Lock()
	fresh := p.appsAt.IsZero() || time.Since(p.appsAt) < 30*time.Minute
	if fresh && len(p.apps) > 0 {
		cachedErr := p.err
		p.mu.Unlock()
		p.ensureBackfill()
		return p.appsSnapshot(), cachedErr
	}
	// 0.6.252：退避窗口内（非手动）→ 不触发面板登录，返回 stale 错误，
	// 避免限流期目录请求反复重试登录续命。
	if !force && !p.lastFailAt.IsZero() && time.Since(p.lastFailAt) < p.failBackoff() {
		staleErr := p.err
		p.mu.Unlock()
		return p.appsSnapshot(), staleErr
	}
	p.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	list, err := p.listApps(cctx)
	apps := make([]AppInfo, 0, len(list))
	if err == nil {
		for _, a := range list {
			ai := AppInfo{
				Key:           a.AppName + "@" + OfficialSourceID,
				AppName:       a.AppName,
				DisplayName:   a.Name,
				LatestVersion: a.Version,
				IconURL:       a.Icon,
				Source:        OfficialSourceID,
				Platform:      "fnos",
			}
			if a.Download > 0 {
				d := int(a.Download)
				ai.DownloadCount = &d
				ai.DownloadScope = "official"
			}
			if len(a.Tags) > 0 {
				ai.Category = a.Tags[0]
			}
			if a.Docker {
				ai.AppType = "docker"
			} else {
				ai.AppType = "fpk"
			}
			apps = append(apps, ai)
		}
	}
	p.mu.Lock()
	if err == nil {
		p.apps = apps
		p.appsAt = time.Now()
		p.err = ""
		p.failCount = 0 // 成功 → 退避清零
		p.lastFailAt = time.Time{}
	} else {
		p.err = err.Error()
		p.lastFailAt = time.Now()
		if p.failCount < 4 {
			p.failCount++ // 30min→1h→2h→2h（封顶）
		}
	}
	perr := p.err
	p.mu.Unlock()
	p.ensureBackfill()
	return p.appsSnapshot(), perr
}

// appsSnapshot 返回缓存列表副本，并从详情缓存回填官方应用的
// 描述/开发者/发布者（列表载荷瘦身：desc 由后台异步补齐）。
func (p *Panel) appsSnapshot() []AppInfo {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	out := make([]AppInfo, len(p.apps))
	copy(out, p.apps)
	p.mu.Unlock()
	p.enrichOfficial(out)
	return out
}

// applyOfficialDetail 把面板 appDetail 回填到官方目录卡（纯函数，便于单测）。
//
// 0.6.659（magpie 身份串源修复）：面板 app/detail 对**已安装在其它机器/其它
// 来源**的同名应用返回的是「已装包」记录——版本是已装版本，distributor /
// maintainer / desc 都是那个包（可能是别人的 fork）的元数据。整包抄到目录
// 版本卡上，就会出现「目录版本 0.1.4409 的卡写着 Blue-Mink 发行 + 别人的
// 简介/开发者」。实测中招三张：magpie、1Panel、qwenpaw。
//
// 护栏：双方版本都非空且**不相等** ⇒ 一个字段都不抄（连描述也不抄），返回
// false；版本相同或任一方缺版本（无法比较）⇒ 视为同一版本，按旧口径只补
// 空字段。比较用 strictVersionEqual（`1.1.3` 与 `1.1.3.0` 视为同版），字面
// 完全相同亦放行（版本串不可解析时也不会误挡）。
func applyOfficialDetail(a *AppInfo, d panel.PanelDetail) bool {
	if a == nil {
		return false
	}
	// 版本在 PanelDetail 顶层（appDetail 子对象不带版本；面板对已装应用
	// 返回的 version 就是**已装包**的版本）。
	// 0.6.660：详情必须能对上**目录条目本身**——版本缺失/不一致一律视为
	// 不可信（面板 appName-only 查询会命中同名的已装包，版本是唯一判别依据）。
	dv := strings.TrimSpace(d.Version)
	av := strings.TrimSpace(a.LatestVersion)
	if dv == "" || av == "" || (dv != av && !strictVersionEqual(dv, av)) {
		return false
	}
	// 0.6.671（new-api 官方卡串源）：版本护栏可被绕过——面板对「同名应用已装
	// 社区包」的 app/detail，顶层 version 可能被回填成**目录版本**，而 appDetail
	// 身份字段仍来自本机安装包（distributor/distributorUrl/maintainer/desc）。
	// 实测：官方 new-api@1.0.0-52 卡写成 Blue-Mink 发行 +
	// https://github.com/Blue-Mink/FnDepot，面板目录真实发布者是 BooNous。
	// ⇒ 非 noinstall（已装包记录）一律不抄：宁可空，也不写错身份。
	if !panelDetailIsCatalogFresh(d) {
		return false
	}
	a.Description = d.AppDetail.Desc
	if a.Maintainer == "" {
		a.Maintainer = d.AppDetail.Maintainer
	}
	if a.MaintainerURL == "" {
		a.MaintainerURL = d.AppDetail.MaintainerURL
	}
	if a.Distributor == "" {
		a.Distributor = d.AppDetail.Distributor
	}
	if a.DistributorURL == "" {
		a.DistributorURL = d.AppDetail.DistributorURL
	}
	if a.SizeBytes == 0 && d.AppDetail.InstallSize > 0 {
		a.SizeBytes = d.AppDetail.InstallSize
	}
	return true
}

// panelDetailIsCatalogFresh 判断面板详情是否代表「目录条目」而非「本机已装包记录」。
//
// 0.6.671（new-api 官方卡串源）：面板 app/detail 顶层 status 直接给出安装态——
// 实测 noinstall = 目录条目，running = 本机已装包记录。空值（旧面板/单测夹具）
// 按目录条目处理，保持向后兼容。
func panelDetailIsCatalogFresh(d panel.PanelDetail) bool {
	st := strings.TrimSpace(d.Status)
	return st == "" || strings.EqualFold(st, "noinstall")
}

// enrichOfficial 用 detailCache 填充官方目录条目的描述与归属信息（幂等）。
func (p *Panel) enrichOfficial(apps []AppInfo) {
	if p == nil || len(apps) == 0 {
		return
	}
	for i := range apps {
		a := &apps[i]
		if a.Source != OfficialSourceID || a.Description != "" {
			continue
		}
		d, ok := p.detailGet(a.AppName, a.LatestVersion)
		if !ok {
			continue
		}
		applyOfficialDetail(a, d) // 版本不符时内部直接放弃（0.6.659）
	}
}

// detailKey 详情缓存键：应用名 + 目录版本（同 appName 的商店条目与已装包
// 是两条不同记录，必须按版本分开缓存，0.6.660）。
func panelDetailKey(appName, version string) string {
	return appName + "@" + strings.TrimSpace(version)
}

// detailGet 查官方应用详情缓存（失败/未取的条目视为不存在）。
// 0.6.313 B4：超过 detailCacheTTL（24h）的条目当 miss（触发重取）。
func (p *Panel) detailGet(appName, version string) (panel.PanelDetail, bool) {
	if p == nil {
		return panel.PanelDetail{}, false
	}
	p.detailMu.Lock()
	defer p.detailMu.Unlock()
	k := panelDetailKey(appName, version)
	e, ok := p.detailCache[k]
	if !ok || !e.ok || time.Since(e.at) > detailCacheTTL || !detailHasContent(e.detail) {
		return panel.PanelDetail{}, false
	}
	// 0.6.671：已装包记录（status != noinstall）不得长期占位——装/卸可能发生在
	// 面板侧（Moo 观测不到操作事件），一直当命中会让错误身份挂到 TTL 到期。
	// 超过宽限期即丢弃当 miss，下一轮回填重取（面板侧卸载后返回目录条目）。
	if !panelDetailIsCatalogFresh(e.detail) && time.Since(e.at) > detailInstalledGrace {
		delete(p.detailCache, k)
		return panel.PanelDetail{}, false
	}
	return e.detail, true
}

// detailHasContent 详情条目是否带「有意义的字段」。
//
// 0.6.662：面板/官方服务对个别条目会返回 200 但 appDetail 全空（版本刚变更、
// 上游临时缺字段）。这类条目曾被当成功缓存（ok=true）吃满 24h TTL，表现是
// 卡面简介/发行者长期空白且不重拉（real-time-bus / tongchuan 等 4 例实测）。
// 视为 miss 后：enrich 跳过、ensureBackfill 下一轮重试，等上游补齐即自动填回。
func detailHasContent(d panel.PanelDetail) bool {
	ad := d.AppDetail
	if strings.TrimSpace(ad.Desc) != "" || strings.TrimSpace(ad.Distributor) != "" ||
		strings.TrimSpace(ad.Maintainer) != "" {
		return true
	}
	return ad.InstallSize > 0
}

// detailSet 写官方详情进常驻缓存（与 ensureBackfill 同格式）。
// 0.6.313 B4：记录写入时刻 + 顺手清理过期条目。
func (p *Panel) detailSet(appName, version string, d panel.PanelDetail) {
	if p == nil {
		return
	}
	p.detailMu.Lock()
	defer p.detailMu.Unlock()
	p.purgeExpiredDetailsLocked()
	p.storeDetailLocked(panelDetailKey(appName, version), d)
}

// storeDetailLocked 写详情条目（调用方须持有 detailMu）。
//
// 0.6.671：目录条目（noinstall）一旦取到就保留到 TTL——已装包记录不得覆盖它，
// 否则「先拿到官方身份、随后装上同名社区包」会把正确身份换成装包元数据。
// detailSet（enrich 路径）与 ensureBackfill 回填都必须走这里。
func (p *Panel) storeDetailLocked(k string, d panel.PanelDetail) {
	if old, ok := p.detailCache[k]; ok && old.ok && detailHasContent(old.detail) &&
		panelDetailIsCatalogFresh(old.detail) && !panelDetailIsCatalogFresh(d) &&
		time.Since(old.at) <= detailCacheTTL {
		return
	}
	p.detailCache[k] = detailEntry{detail: d, ok: true, at: time.Now()}
}

// InvalidateDetails 丢弃某应用的官方详情缓存（0.6.671）。
//
// 安装/更新/卸载会改变面板 app/detail 的返回语义（目录条目 ↔ 已装包记录），
// 由 finalizeOp 在操作终态调用，避免错误身份继续挂在官方卡上。
func (p *Panel) InvalidateDetails(appName string) {
	if p == nil || strings.TrimSpace(appName) == "" {
		return
	}
	prefix := strings.TrimSpace(appName) + "@"
	p.detailMu.Lock()
	for k := range p.detailCache {
		if strings.HasPrefix(k, prefix) {
			delete(p.detailCache, k)
		}
	}
	p.detailMu.Unlock()
}

// purgeExpiredDetailsLocked 0.6.313 B4：清掉超过 detailCacheTTL 的
// detailCache 条目（写入时顺手清理——缓存规模 ~388 条，写时刻清理足够；
// 失败条目同样过期，重取时重新记录）。调用方须持有 detailMu。
func (p *Panel) purgeExpiredDetailsLocked() {
	now := time.Now()
	for k, e := range p.detailCache {
		if now.Sub(e.at) > detailCacheTTL {
			delete(p.detailCache, k)
		}
	}
}

// ensureBackfill 异步回填官方应用详情：面板 app/list 不带描述字段，
// 列表简介/详情页归属信息必须逐条 app/detail 拉取（New Store 1.20.12
// 同款方案）。并发 8、单轮预算 10 分钟；成功条目常驻缓存，失败条目
// 下一轮（下次目录刷新/进程重启）重试。
func (p *Panel) ensureBackfill() {
	if p == nil || p.client == nil {
		return
	}
	p.mu.Lock()
	type nameVer struct{ name, version string }
	names := make([]nameVer, 0, len(p.apps))
	for _, a := range p.apps {
		names = append(names, nameVer{name: a.AppName, version: a.LatestVersion})
	}
	p.mu.Unlock()
	if len(names) == 0 {
		return
	}
	// detailFn 测试构造的 Panel 可能未注入 —— 兜底到面板客户端。
	dfn := p.detailFn
	if dfn == nil {
		dfn = p.client.AppDetailAt
	}

	p.detailMu.Lock()
	if p.backfilling {
		p.detailMu.Unlock()
		return
	}
	missing := 0
	for _, n := range names {
		if e, ok := p.detailCache[panelDetailKey(n.name, n.version)]; !ok || !e.ok || !detailHasContent(e.detail) {
			missing++
		}
	}
	if missing == 0 {
		p.detailMu.Unlock()
		return
	}
	p.backfilling = true
	p.detailMu.Unlock()

	go func() {
		defer func() {
			p.detailMu.Lock()
			p.backfilling = false
			p.detailMu.Unlock()
		}()
		deadline := time.Now().Add(10 * time.Minute)
		sem := make(chan struct{}, 8)
		var wg sync.WaitGroup
		for _, n := range names {
			p.detailMu.Lock()
			if e, ok := p.detailCache[panelDetailKey(n.name, n.version)]; ok && e.ok && detailHasContent(e.detail) {
				p.detailMu.Unlock()
				continue
			}
			p.detailMu.Unlock()
			if time.Now().After(deadline) {
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(name, version string) {
				defer wg.Done()
				defer func() { <-sem }()
				cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				d, err := dfn(cctx, name, version)
				p.detailMu.Lock()
				// 0.6.313 B4：写入记时刻 + 顺手清理过期条目
				p.purgeExpiredDetailsLocked()
				k := panelDetailKey(name, version)
				if err == nil && d != nil {
					p.storeDetailLocked(k, *d)
				} else if _, done := p.detailCache[k]; !done {
					// 仅首记失败（ok=false），保留下一轮重试机会
					p.detailCache[k] = detailEntry{detail: panel.PanelDetail{AppName: name}, ok: false, at: time.Now()}
				}
				p.detailMu.Unlock()
			}(n.name, n.version)
		}
		wg.Wait()
	}()
}

// LastError 只读返回官方应用中心连接的最后一个错误串（空 = 无错误）。
// 0.6.326 通知批次「官方源连接失效」巡检用；对既有行为零影响（纯读）。
func (p *Panel) LastError() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// CachedAppCount 只读返回官方目录缓存条目数（0 = 无缓存/未连接）。
func (p *Panel) CachedAppCount() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.apps)
}

// sourceEntry 官方源在 /api/sources 的条目（置顶，不可删）。
// 0.6.255：官方源恒存在（Alive），未授权时 AppCount=0 + 错误提示引导连接。
func (p *Panel) sourceEntry() SourceEntry {
	if p == nil {
		return SourceEntry{}
	}
	n := len(p.apps)
	e := SourceEntry{
		ID:       OfficialSourceID,
		Name:     "飞牛应用中心",
		URL:      "本机官方应用中心（OAuth 免登录连接）",
		AppCount: n,
		Enabled:  true,
	}
	if !p.appsAt.IsZero() {
		e.LastFetched = p.appsAt.Format(time.RFC3339)
	}
	// 未连接（OAuth 未授权且无缓存）→ 行内错误提示引导授权。
	p.mu.Lock()
	e.Error = p.err
	p.mu.Unlock()
	if e.Error == "" && n == 0 {
		e.Error = "未连接：点右侧 🔑 授权官方应用中心"
	}
	return e
}

// panelInstallParams 官方安装的附加参数（?panel=<json>）。
type panelInstallParams struct {
	VolumeID int `json:"volumeID"`
}

// parsePanelParams 解析 ?panel 参数。
func parsePanelParams(r *http.Request) panelInstallParams {
	var p panelInstallParams
	if raw := r.URL.Query().Get("panel"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &p)
	}
	return p
}

// isPanelApp 目录条目是否走面板 cloud 通道。
func (s *Server) isPanelApp(ai AppInfo) bool {
	// 0.6.255：官方源恒存在；是否可安装取决于 OAuth 会话（listApps 报错
	// 会透传「未连接」提示）。
	return ai.Source == OfficialSourceID
}

// panelApp 查官方目录里的应用（sourceID 等安装所需字段）。
// 0.6.253：走包装后的 listApps —— OAuth 有效会话免面板登录，失效回退面板。
func (s *Server) panelApp(appName string) (*panel.PanelApp, error) {
	list, err := s.Panel.listApps(context.Background())
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].AppName == appName {
			return &list[i], nil
		}
	}
	return nil, errors.New("官方目录里没有该应用（请点「立即检查」后重试）")
}

// panelDefaultVolume cloud 安装建议卷。
func (s *Server) panelDefaultVolume() int {
	if s.cfg().InstallVolume > 0 {
		return s.cfg().InstallVolume
	}
	return 1
}

// runPanelInstall 官方 cloud 安装：依赖（自动填充）→ 主应用 → 验证。
func (s *Server) runPanelInstall(ctx context.Context, appName string, pparams panelInstallParams, wizardParams []panel.WizardParam, userAccess *bool, progress func(string, float64)) error {
	volume := pparams.VolumeID
	if volume <= 0 {
		volume = s.panelDefaultVolume()
	}
	// 0.6.347：官方云通道（依赖预装 / 下载 / 安装）与 FPK 安装共用同一道
	// 容量 1 闸门——daemon 任务表同一时刻只认一个任务。
	if s.Pipe != nil && s.Pipe.Gate != nil {
		release, err := s.Pipe.Gate.Acquire(ctx, func(pos int) {
			progress(fmt.Sprintf("等待安装队列（前面还有 %d 个任务）…", pos), 1)
		})
		if err != nil {
			return fmt.Errorf("等待平台通道失败: %w", err)
		}
		defer release()
	}

	// 已安装官方应用 → 就地升级（与应用中心 UI「更新」按钮同一路径）。
	if ia, err := platform.SingleInstalled(ctx, appName); err == nil && ia != nil && ia.Version != "" {
		return s.runOfficialUpgrade(ctx, appName, wizardParams, userAccess, progress)
	}

	// 1) 依赖：详情来自 OAuth 缓存/实时查询（0.6.251 起安装本体已不依赖
	// 面板，依赖清单由官方目录提供）——未连接时跳过预装，缺依赖由
	// app-center 在安装时报错（诚实失败，不静默装错东西）。
	var depApps []panel.PanelDepApp
	if s.Panel != nil {
		// 0.6.253：detailFn 已包 OAuth 免登录通道（WireOfficialOAuth），
		// 0.6.255：纯 OAuth（未连接时返回「未连接」错误，走 progress 提示）。
		detail, err := s.Panel.detailFn(ctx, appName, "")
		if err != nil {
			progress(fmt.Sprintf("获取依赖信息失败（%s），继续尝试安装…", err.Error()), 3)
		} else {
			depApps = detail.InstallDepApps
		}
	}
	for _, dep := range depApps {
		if dep.Status != "noinstall" {
			progress(fmt.Sprintf("依赖 %s 已安装（%s），跳过", dep.Name, dep.Status), 4)
			continue
		}
		progress(fmt.Sprintf("安装依赖 %s v%s…", dep.Name, dep.Version), 6)
		// 依赖安装不携带主应用的用户授权决策（仅目标应用安装/升级传递）。
		if err := s.daemonInstallOne(ctx, dep.AppName, dep.SourceID, dep.Version, volume, nil, nil, progress); err != nil {
			return fmt.Errorf("依赖 %s 安装失败: %w", dep.Name, err)
		}
	}

	// 2) 主应用（daemon cloud 通道，无需面板登录）
	pa, err := s.panelApp(appName)
	if err != nil {
		return err
	}
	progress(fmt.Sprintf("安装 %s v%s…", appName, pa.Version), 10)
	if err := s.daemonInstallOne(ctx, appName, pa.SourceID, pa.Version, volume, wizardParams, userAccess, progress); err != nil {
		return err
	}

	// 3) 验证出现在已安装列表
	return s.verifyPanelInstalled(ctx, appName)
}

// runOfficialUpgrade 已装官方应用就地升级（与应用中心 UI「更新」按钮同一
// 路径，保留 @appdata）。手动更新与「自动更新应用」共用。
// 目标版本优先取 daemon upgradeInfo（平台权威），目录版本兜底：目录滞后时
// 走下载通道只会拉到目录里的旧包（实测 trim.preview：目录 0.1.16 vs
// 升级目标 0.2.4）。无更高版本时返回错误（调用方展示/记录）。
func (s *Server) runOfficialUpgrade(ctx context.Context, appName string, wizardParams []panel.WizardParam, userAccess *bool, progress func(string, float64)) error {
	ia, err := platform.SingleInstalled(ctx, appName)
	if err != nil || ia == nil || ia.Version == "" {
		return fmt.Errorf("%s 不在已装列表，无法升级", appName)
	}
	target := ""
	if ia.UpgradeInfo != nil && ia.UpgradeInfo.Version != "" {
		target = ia.UpgradeInfo.Version
	}
	if pa, err := s.panelApp(appName); err == nil && pa != nil && pa.Version != "" &&
		(target == "" || compareVersions(pa.Version, target) > 0) {
		target = pa.Version
	}
	if target == "" || compareVersions(target, ia.Version) <= 0 {
		return fmt.Errorf("没有可更新的更高版本（当前 %s）", ia.Version)
	}
	progress(fmt.Sprintf("升级 %s → v%s（官方通道，保留数据）…", appName, target), 2)
	params := make([]platform.WizardParam, 0, len(wizardParams))
	for _, p := range wizardParams {
		params = append(params, platform.WizardParam{Key: p.Key, Value: p.Value})
	}
	if err := platform.UpgradeCloudWithScope(ctx, appName, ia.SourceID, target, params, userAccess, func(pct float64) {
		progress(fmt.Sprintf("升级 %s → v%s…", appName, target), pct)
	}); err != nil {
		// 结果未知 ≠ 失败：平台在任务完成或预检拒绝后都会回收任务记录
		// （0.6.342 已为启停修过同一范式，官方升级路径此前漏了这一条）。
		// 用权威已装列表按版本复核，达标即视为成功。
		if errors.Is(err, platform.ErrTaskOutcomeUnknown) {
			if ia2, e2 := platform.SingleInstalled(ctx, appName); e2 == nil && ia2 != nil &&
				ia2.Version != "" && compareVersions(ia2.Version, target) >= 0 {
				progress(fmt.Sprintf("%s 已升级到 v%s（任务记录已回收）", appName, target), 100)
				return nil
			}
		}
		return err
	}
	if ia2, err := platform.SingleInstalled(ctx, appName); err == nil && ia2 != nil && ia2.Version != "" {
		if compareVersions(ia2.Version, target) < 0 {
			return fmt.Errorf("升级未生效: 当前版本 %s，预期 %s", ia2.Version, target)
		}
	}
	progress(fmt.Sprintf("%s 已升级到 v%s", appName, target), 100)
	return nil
}

// daemonInstallOne 单个官方应用：daemon cloud 下载 → install/task → 轮询。
// 走 /var/run/com.trim.app.center.sock（daemon 通道），全程无需面板登录；
// 与应用中心 UI「安装」按钮同路径（0.6.251 起替换面板 HTTP 通道）。
func (s *Server) daemonInstallOne(ctx context.Context, appName, sourceID, version string, volume int, customParams []panel.WizardParam, userAccess *bool, progress func(string, float64)) error {
	if sourceID == "" {
		return errors.New("缺少应用中心 sourceID（目录数据可能过期，请点「立即检查」后重试）")
	}
	params := make([]platform.WizardParam, 0, len(customParams))
	for _, p := range customParams {
		params = append(params, platform.WizardParam{Key: p.Key, Value: p.Value})
	}
	return platform.InstallCloudWithScope(ctx, appName, sourceID, version, volume, s.installAutoStart(), params, userAccess, func(pct float64) {
		progress(fmt.Sprintf("从官方应用中心下载并安装 %s… %d%%", appName, int(pct)), pct)
	})
}

// verifyPanelInstalled 等待官方应用出现在 daemon 已安装列表。
func (s *Server) verifyPanelInstalled(ctx context.Context, appName string) error {
	deadline := time.Now().Add(60 * time.Second)
	for {
		if list, err := platform.ListInstalled(ctx); err == nil {
			for _, a := range list {
				// 0.6.684：官方目录名与 daemon 已装名大小写可能不同。
				if strings.EqualFold(a.AppName, appName) {
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			return errors.New("安装已提交，但 60s 内未出现在已安装列表")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// panelWizard GET /api/apps/{key}/wizard（官方应用）：取 install/info 向导定义
// （daemon 通道），包未下载时才先触发官方下载。
//
// 0.6.595：改为**幂等**——前端「先 stage 下载（进度可见）→ 再弹安装确认 → 取向导」
// 的流程里，包在 stage 阶段已经落盘，此时 install/info 是毫秒级快路径。
// 旧实现无条件先 panelDownloadOnly，会在「前端已经下过」时二次下载（浪费整包带宽、
// 用户还会看到确认后又卡住数分钟）。现在只在快路径失败（包未下载/被清理/直接
// 请求本端点）时才下载并重取，两种路径的错误回包形状完全一致。
func (s *Server) panelWizard(w http.ResponseWriter, r *http.Request, appName string) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Minute)
	defer cancel()
	pa, err := s.panelApp(appName)
	if err != nil {
		writeJSON(w, addScopeFields(map[string]any{"appname": appName, "has_wizard": false, "error": err.Error()}, nil, nil))
		return
	}
	info, err := platform.FetchCloudWizard(ctx, appName, pa.Version)
	if err != nil {
		// 快路径失败（包还没下载）→ 下载兜底后重取一次。
		if _, derr := s.panelDownloadOnly(ctx, appName, pa.SourceID, pa.Version, s.panelDefaultVolume()); derr != nil {
			writeJSON(w, addScopeFields(map[string]any{"appname": appName, "has_wizard": false, "error": derr.Error()}, nil, nil))
			return
		}
		info, err = platform.FetchCloudWizard(ctx, appName, pa.Version)
		if err != nil {
			writeJSON(w, addScopeFields(map[string]any{"appname": appName, "has_wizard": false, "error": err.Error()}, nil, nil))
			return
		}
	}
	writeJSON(w, addScopeFields(map[string]any{
		"appname":           appName,
		"version":           pa.Version,
		"has_wizard":        info.HasWizard,
		"content":           info.Content,
		"install_volume_id": s.panelDefaultVolume(),
	}, info.APIScope, info.OldAPIScope))
}

// panelDownloadOnly 仅触发官方下载并等待完成（向导前置），走 daemon 通道
// （无需面板登录）。返回下载完成后安装包在应用中心下载目录
// （/vol1/appcenter-downloads/）的路径：FPK 应用 = .fpk 文件；
// 原生应用 = TPK 解压目录（无 FPK 安装包）。
func (s *Server) panelDownloadOnly(ctx context.Context, appName, sourceID, version string, volume int) (string, error) {
	return platform.DownloadCloud(ctx, appName, sourceID, version, volume, nil)
}

// panelDetail GET /api/apps/{key}/panel-detail：官方应用详情 + 依赖 + 建议卷。
// 详情优先走 ensureBackfill 的常驻缓存（warm 后零网络，打开详情不再「卡一下」）；
// 缓存未命中（首开/回填未完成）才实时请求面板，并把结果写回缓存。
func (s *Server) panelDetail(w http.ResponseWriter, r *http.Request, appName, version string, catalog []AppInfo) {
	var detail panel.PanelDetail
	if d, ok := s.Panel.detailGet(appName, version); ok {
		detail = d
	} else {
		// 0.6.255：走 OAuth 包装的 detailFn（未连接时透传「未连接」错误）
		// 0.6.660：带目录版本，避免拿到同名的已装包记录（身份串源根因）
		d, err := s.Panel.detailFn(r.Context(), appName, version)
		if err != nil || d == nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		s.Panel.detailSet(appName, version, *d)
		detail = *d
	}
	// 依赖同名条目（目录里已有的同名应用，供「用已有的」选择）：
	// catalog 由调用方（appPanelDetail）构建一次传入，避免重复 buildCatalog。
	sameName := make(map[string][]string)
	for _, dep := range detail.InstallDepApps {
		var names []string
		for _, other := range catalog {
			if other.AppName == dep.AppName {
				label := other.DisplayName + " v" + other.InstalledVersion
				if other.Source != "" && other.Source != OfficialSourceID {
					label += "（" + other.Source + "）"
				}
				names = append(names, label)
			}
		}
		if len(names) > 0 {
			sameName[dep.AppName] = names
		}
	}
	vol := s.panelDefaultVolume()
	// 0.6.325 G4：卷号附 /volN 路径（与 volumeOptions 同判法：目录存在才给），
	// 双卷用户在云安装确认框能看出装到哪块盘。
	volPath := ""
	if vol > 0 && vol <= 8 {
		p := fmt.Sprintf("/vol%d", vol)
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			volPath = p
		}
	}
	// 0.6.325 C1：卷友好名透出（与 VolumeOption.Name 同源——当前来源不可用恒空，
	// 前端有 name 才用 name、无则回落「卷 N」；来源可用时 volumeOptions 回填即全链路生效）
	volName := ""
	writeJSON(w, map[string]any{
		"app":            detail,
		"volume":         vol,
		"volume_path":    volPath,
		"volume_name":    volName,
		"same_name_apps": sameName,
	})
}

// panelIconFetch 以面板身份取官方图标（24h 内存缓存），只取数不写响应，
// 便于 appAsset 编排「官方通道失败 → 社区通道兜底」。
func (s *Panel) panelIconFetch(ctx context.Context, key, iconURL string) ([]byte, string, error) {
	p := s
	p.iconCacheMu.Lock()
	if e, ok := p.iconCache[key]; ok && time.Since(e.at) < iconCacheTTL {
		p.iconCacheMu.Unlock()
		return e.data, e.ctype, nil
	}
	p.iconCacheMu.Unlock()

	fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, ctype, err := p.client.Fetch(fctx, iconURL)
	if err != nil {
		return nil, "", err
	}
	if ctype == "" {
		ctype = "image/png"
	}
	// 0.6.201 官方图标同样降采样（2026-09 实测 clientlink 官方图标 783KB）；
	// 缩后字节进 24h 缓存，避免每次请求重传全尺寸原图
	data, ctype, _ = downsampleIcon(data, ctype)
	p.iconCacheMu.Lock()
	p.iconCache[key] = iconEntry{data: data, ctype: ctype, at: time.Now()}
	if len(p.iconCache) > 1000 {
		var keys []string
		for k := range p.iconCache {
			keys = append(keys, k)
		}
		for i := 0; i < len(keys)/2; i++ {
			delete(p.iconCache, keys[i])
		}
	}
	p.iconCacheMu.Unlock()
	return data, ctype, nil
}
