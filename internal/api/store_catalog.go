package api

import (
	"context"
	"log"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"moo/internal/config"
	"moo/internal/lang"
	"moo/internal/platform"
	"moo/internal/source"
)

// catalogRebuildWait 0.6.313 B4/F11：重建进行中且**无旧数据**（刚失效/首次）
// 时并发请求的等待上限——超时也返回旧数据（或自行重建），绝不无限阻塞请求
// （重建本身不受影响，完成后自然换上新数据）。
// 0.6.686：过期 + 重建中 + 有旧数据时不再等待（立即返回旧数据，见 cachedCatalog）。
const catalogRebuildWait = 2 * time.Second

// catalogListInstalledFunc 是 0.6.686 的单测缝类型：生产由 Server 字段为空时
// 回落到 platform.ListInstalled；测试可注入空 daemon，避免依赖宿主 socket。
type catalogListInstalledFunc func(context.Context) ([]platform.InstalledApp, error)

// 短超时上限——实测 trim_app_center /rpc/v1/app/installed 固定约 5s，
// 8s 既有余量又能挡住挂死；超时/失败回退上一次成功快照（测试可缩短）。
var catalogInstalledTimeout = 8 * time.Second

// cachedCatalog 返回目录缓存（共享只读切片）。
// 0.6.313 B4/F11：锁内只判新鲜度；重建在锁外（singleflight：原子标志 +
// done channel，无第三方库）+ stale-while-revalidate：
//   - 新鲜（TTL 内，默认 60s，env MOO_CATALOG_TTL 可覆盖）→ 返回缓存；
//   - 过期且有旧数据 → **立即返回旧数据**（不阻塞），锁外触发后台重建；
//     重建进行中（catalogBuilding=true）且已有旧数据时调用方同样**立即返回
//     旧数据**，不等 done（0.6.686：实测重建约 5s，等待曾拖慢 /api/dedup 等）；
//     仅在无旧数据（stale==nil，刚失效/首次）时方等 done（上限 2s）；
//   - 过期且 catalogData==nil（刚失效）→ 同步重建（失效后无旧数据可给，
//     保安装/更新/档位切换反馈即时）。
//
// 重建（ListInstalled unix socket RPC + 1700+ 条目合并，实测 200-750ms）
// 在锁外跑，其他目录端点（详情/dedup/recommended）不再排队等它。
// l = 目录语言（0.6.269）：请求路径传 lang.From(r.Context())，
// 后台路径传 s.bgLang()。只读约束：调用方不得修改元素字段
// （列表瘦身等写操作先 cachedCatalogCopy）。
func (s *Server) cachedCatalog(l string) []AppInfo {
	s.catalogMu.Lock()
	ttl := s.catalogTTLValueLocked()
	if s.catalogData != nil && time.Since(s.catalogAt) < ttl {
		data := s.catalogData
		s.catalogMu.Unlock()
		return data // 新鲜：直接返回
	}
	stale := s.catalogData
	if s.catalogBuilding {
		// 0.6.686：已有旧切片 → 立即返回旧数据，不再等 catalogRebuildWait
		// （重建约 5s，等待会把首屏 /api/dedup 等请求白拖 2s）。
		// 单飞/锁不变：在途重建（catalogRebuildDone）照常在锁外完成并原子换入。
		if stale != nil {
			s.catalogMu.Unlock()
			return stale
		}
		// 无旧数据（刚失效/首次）：重建已在进行，有上限等待
		done := s.catalogRebuildDone
		s.catalogMu.Unlock()
		select {
		case <-done:
		case <-time.After(catalogRebuildWait): // 超时不阻塞
		}
		s.catalogMu.Lock()
		defer s.catalogMu.Unlock()
		if s.catalogData != nil {
			return s.catalogData // 重建已完成（原子交换）
		}
		if stale != nil {
			return stale // 超时/重建未完成：给旧数据
		}
		// 极端情况（重建 >2s 且刚失效无旧数据）：自己重建，保证响应不空。
		// 并发双重建在此角落可接受（buildCatalog 幂等，结果一致）。
		s.catalogMu.Unlock()
		data := s.buildCatalog(l)
		ov := computeSourceOverlap(data) // 0.6.326z：源重合率与目录同步重算（锁外）
		s.catalogMu.Lock()
		s.catalogData = data
		s.catalogAt = time.Now()
		s.catalogOverlap = ov
		// 0.6.326z5 R1：本路径必然是 nil→首次构建（上一分支已排除非 nil），
		// 属同一代（那次失效已推进过代际），故不重复推进 body 代际。
		return data
	}
	// 本调用方是唯一构建者：标记进行中，锁外重建。
	s.catalogBuilding = true
	done := make(chan struct{})
	s.catalogRebuildDone = done
	s.catalogMu.Unlock()
	if stale != nil {
		// SWR：立即返回旧数据，后台重建（并发调用方有旧数据时同样立即返回）。
		go s.finishCatalogRebuild(l, done)
		return stale
	}
	// 刚失效/首次构建：同步重建（安装/更新/档位切换的即时反馈）。
	s.finishCatalogRebuild(l, done)
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()
	return s.catalogData
}

// finishCatalogRebuild 锁外执行重建，完成后锁内原子交换结果
// （building 标志 + done channel 统一在此收尾）。buildCatalog 自身不取
// catalogMu，锁外调用安全。
func (s *Server) finishCatalogRebuild(l string, done chan struct{}) {
	defer close(done)
	data := s.buildCatalog(l)
	ov := computeSourceOverlap(data) // 0.6.326z：源重合率与目录同生命周期（锁外算，毫秒级）
	s.catalogMu.Lock()
	// 0.6.326z5 R1：本次是否**覆盖已有目录切片**（真正意义上的「换入新
	// 一代内容」）。nil→首次构建（刚失效后的同步重建）不算新一代：那次
	// 失效本身已经清过 body 缓存并推进过代际，而「自己触发的重建」若也
	// 推进代际，会把本请求刚 marshal 出来的当前代体判成旧代 → 白丢一次
	// 缓存（0.6.313 B4 的「失效后下次请求重建 body」契约随之破坏）。
	replaced := s.catalogData != nil
	s.catalogData = data
	s.catalogAt = time.Now()
	s.catalogBuilding = false
	// 0.6.326z：与目录数据同一次原子交换，读方（listSources）只会看到同一代信号。
	if ov == nil {
		ov = map[string]SourceOverlap{}
	}
	s.catalogOverlap = ov
	s.catalogMu.Unlock()
	if replaced {
		// 0.6.326z5 R1：目录前进（换入含新卡的切片）→ body 缓存同代作废。
		// 旧实现此处不清体缓存：SWR 后台重建换入新目录后既不作废 body，也
		// 没有后续失效事件 ⇒ 基于旧代目录 marshal 的响应体长期驻留。
		s.advanceCatalogBodyGen()
	}
}

// catalogTTLValueLocked 返回生效的目录 TTL（调用方须持有 s.catalogMu）。
// 优先级：显式设置 s.catalogTTL（测试用）> env MOO_CATALOG_TTL（逃生阀：
// 设 "5s" 即回到 0.6.312 行为）> 默认 60s。env 只解析一次并记忆化；
// 非法值 log 警告并回退 60s。
func (s *Server) catalogTTLValueLocked() time.Duration {
	if s.catalogTTL > 0 {
		return s.catalogTTL
	}
	if s.catalogTTLMemo > 0 {
		return s.catalogTTLMemo
	}
	d := 60 * time.Second // 0.6.313 B4：5s → 60s（事件驱动失效，见 invalidateCatalog 纪律）
	if v := os.Getenv("MOO_CATALOG_TTL"); v != "" {
		if p, err := time.ParseDuration(v); err == nil && p > 0 {
			d = p
		} else {
			log.Printf("[catalog] MOO_CATALOG_TTL=%q 非法（应为 90s/1m/60s 等 duration），用默认 60s", v)
		}
	}
	s.catalogTTLMemo = d
	return d
}

// cachedCatalogCopy 返回可安全修改的副本（1700+ 结构体浅拷贝，约百微秒）。
func (s *Server) cachedCatalogCopy(l string) []AppInfo {
	c := s.cachedCatalog(l)
	out := make([]AppInfo, len(c))
	copy(out, c)
	return out
}

// invalidateCatalog 安装/更新/卸载/启停/源同步等改变目录内容的操作后调用。
// 纪律（0.6.313 B4）：任何改变目录内容/已装状态/官方卡的新写入口必须调
// 本函数（含官方 OAuth 授权完成/登出）——漏调 = 目录 + body 缓存最长
// TTL（默认 60s）陈旧。
func (s *Server) invalidateCatalog() {
	s.catalogMu.Lock()
	s.catalogData = nil
	s.catalogAt = time.Time{}
	s.catalogOverlap = nil // 0.6.326z：重合率与目录同生共死（重建时重算）
	// F11：若重建正进行，置回未构建态；在途的 finishCatalogRebuild 随后
	// 会写入新数据（比失效点更新，直接覆盖无害）。
	s.catalogBuilding = false
	s.catalogRebuildDone = nil
	s.catalogMu.Unlock()
	// 0.6.313 B4：body 缓存与目录缓存同一钩子一并失效。
	// 0.6.326z5 R1：同时推进代际号（在途的 marshal 落盘前会复核它）。
	s.advanceCatalogBodyGen()
}

// advanceCatalogBodyGen 目录代际前进：作废 /api/apps body 缓存并 ++ 代际号。
// 不变量（0.6.326z5 R1）：**body 缓存必须与目录同代**——任何换入新目录
// 切片的路径都必须调用本函数，否则基于旧代目录 marshal 出来的响应体会被
// 长期驻留（无后续失效事件，直到下一次 invalidateCatalog，实测可 >150s）。
// 调用方不得持 catalogBodyMu；不得持 catalogMu 后再调（本函数只取
// catalogBodyMu，锁序与 invalidateCatalog 一致：catalogMu → catalogBodyMu）。
func (s *Server) advanceCatalogBodyGen() {
	s.catalogBodyMu.Lock()
	s.catalogBodyGen++
	s.catalogBody = nil
	s.catalogBodyETag = ""
	s.catalogBodyMu.Unlock()
}

// catalogListInstalled 0.6.686：给平台 ListInstalled 加短超时（默认 8s，
// catalogInstalledTimeout），并保留上一次成功快照作失败/超时回退：
//   - 成功：更新快照并返回本次结果；
//   - 失败/超时：log 警告并返回旧快照（无快照返回 nil）。
//
// 不改变平台 daemon 实现与其他调用点。
func (s *Server) catalogListInstalled() []platform.InstalledApp {
	ctx, cancel := context.WithTimeout(context.Background(), catalogInstalledTimeout)
	defer cancel()
	fn := s.catalogListInstalledFn
	if fn == nil {
		fn = platform.ListInstalled
	}
	installed, err := fn(ctx)
	if err == nil {
		s.catalogInstalledMu.Lock()
		s.catalogInstalledSnapshot = append([]platform.InstalledApp(nil), installed...)
		s.catalogInstalledMu.Unlock()
		return installed
	}
	s.catalogInstalledMu.Lock()
	snap := s.catalogInstalledSnapshot
	s.catalogInstalledMu.Unlock()
	if ctx.Err() == context.DeadlineExceeded {
		log.Printf("[catalog] ListInstalled 超时（%s），回退上一次成功快照 %d 条", catalogInstalledTimeout, len(snap))
	} else {
		log.Printf("[catalog] ListInstalled 失败: %v，回退上一次成功快照 %d 条", err, len(snap))
	}
	if snap == nil {
		return nil
	}
	return append([]platform.InstalledApp(nil), snap...)
}

// buildCatalog 合并应用源元数据与 daemon 安装状态，生成前端 AppInfo 列表。
// 目录里存在但本机未装的 → installed=false；本机已装但不在任何源里的
// （系统自带 / 源删了）也列入，保证「已装」页完整。
// l = 目录语言（0.6.269）：官方目录条目（Panel.Apps）按此语言取名称/简介。
func (s *Server) buildCatalog(l string) []AppInfo {
	all := s.Src.Apps("", "")
	installed := s.catalogListInstalled()
	byName := make(map[string]platform.InstalledApp, len(installed))
	for _, ia := range installed {
		byName[ia.AppName] = ia
	}

	out := make([]AppInfo, 0, len(all)+len(installed))
	seen := map[string]bool{}

	// 同名条目预计数（O(n)）——KeyOf 逐个扫 all 是 O(n²) 热点。
	nameCount := make(map[string]int, len(all))
	for _, a := range all {
		nameCount[a.Name]++
	}

	for _, a := range all {
		ai := toAppInfo(a, nameCount[a.Name])
		if ia, ok := byName[a.Name]; ok {
			fillInstalled(&ai, ia)
		}
		out = append(out, ai)
		seen[a.Name] = true
	}

	for name, ia := range byName {
		if seen[name] {
			continue
		}
		ai := AppInfo{
			Key:              name,
			AppName:          name,
			DisplayName:      ia.Name,
			IconURL:          ia.Icon, // 面板静态图标 /app-center-static/icon/<app>/icon.png
			Installed:        true,
			InstalledVersion: ia.Version,
			InstalledFPKVer:  ia.Version,
		}
		fillInstalled(&ai, ia)
		out = append(out, ai)
	}

	// 模糊匹配：已装与目录 appname 存在大小写/分隔符漂移时
	// （如已装 "KmsActivator" ↔ 目录 "kms-activator"），把目录元数据
	// （简介/源/版本/下载链接）链接到已装条目，并移除重复的未装条目
	{
		normName := func(s string) string {
			var b strings.Builder
			for _, r := range strings.ToLower(s) {
				if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
					b.WriteRune(r)
				}
			}
			return b.String()
		}
		catalogIdx := make(map[string][]int) // 归一化名 → out 下标列表（仅未装条目）
		for i := range out {
			nm := normName(out[i].AppName)
			if !out[i].Installed {
				catalogIdx[nm] = append(catalogIdx[nm], i)
			}
		}
		i := 0
		for i < len(out) {
			ai := &out[i]
			linked := false
			if ai.Installed && ai.Source == "" {
				if idxs, ok := catalogIdx[normName(ai.AppName)]; ok {
					// 0.6.174：同名候选优先连「与已装版本一致的条目」（同一
					// 源作者最可能），其余按原顺序；逐一过显示名防误连。
					var order []int
					for _, k := range idxs {
						if out[k].LatestVersion == ai.InstalledVersion {
							order = append(order, k)
						}
					}
					for _, k := range idxs {
						if out[k].LatestVersion != ai.InstalledVersion {
							order = append(order, k)
						}
					}
					for _, ci := range order {
						c := &out[ci]
						// 显示名也要对上，防止归一化碰撞误连
						if c.DisplayName == "" || strings.EqualFold(c.DisplayName, ai.DisplayName) {
							ai.Description = c.Description
							ai.Source = c.Source
							ai.Category = c.Category
							ai.AppType = c.AppType
							ai.DownloadCount = c.DownloadCount
							ai.DownloadCurrent = c.DownloadCurrent
							ai.DownloadScope = c.DownloadScope
							ai.DownloadExcluded = c.DownloadExcluded
							ai.ReleaseURL = c.ReleaseURL
							ai.ReleaseNotes = c.ReleaseNotes
							ai.Changelog = c.Changelog
							ai.Homepage = c.Homepage
							ai.SizeBytes = c.SizeBytes
							ai.Sha256 = c.Sha256
							ai.HasReadme = c.HasReadme
							ai.PreviewCount = c.PreviewCount
							ai.PreviewURLs = c.PreviewURLs
							ai.PostInstallNote = c.PostInstallNote
							ai.Maintainer = c.Maintainer
							ai.MaintainerURL = c.MaintainerURL
							ai.Distributor = c.Distributor
							ai.DistributorURL = c.DistributorURL
							if c.LatestVersion != "" {
								ai.LatestVersion = c.LatestVersion
								if ai.InstalledVersion != "" && c.LatestVersion != ai.InstalledVersion &&
									compareVersions(c.LatestVersion, ai.InstalledVersion) > 0 {
									ai.HasUpdate = true
									ai.AvailableVersion = c.LatestVersion
								}
							}
							// 移除重复的未装目录条目
							out = append(out[:ci], out[ci+1:]...)
							for k, v := range catalogIdx {
								for m := len(v) - 1; m >= 0; m-- {
									if v[m] == ci {
										v = append(v[:m], v[m+1:]...)
									} else if v[m] > ci {
										v[m]--
									}
								}
								if len(v) == 0 {
									delete(catalogIdx, k)
								} else {
									catalogIdx[k] = v
								}
							}
							linked = true
							break
						}
					}
				}
			}
			if !linked {
				i++
			}
		}
	}

	// 官方应用中心目录（0.6.255 起恒并入，纯 OAuth 通道；未授权时
	// Apps 返回空列表 + 错误，下方 len>0 守卫自然跳过）。
	// 0.6.336（C 方案）：官方条目**独立成卡**，不再吞并同名社区卡——社区源
	// 卡恢复正常可见与可筛（fnos-store 175 条全部可见），官方卡走面板通道、
	// 社区卡走 FPK 通道，源徽章与安装通道自洽。byName 用于给新造的官方卡
	// 复用 daemon 安装态（否则官方卡永远显示未装）。
	if s.Panel != nil {
		// 0.6.269：官方目录条目按请求/配置语言取名称与简介
		if official, _ := s.Panel.Apps(lang.WithContext(context.Background(), l)); len(official) > 0 {
			out = mergeOfficialCards(out, official, byName)
		}
	}

	// 官方卡预览借用：官方合并只并入「第一个同名社区条目」，那个源可能
	// 没声明 preview_urls，而别的源声明了（实测 EasyTier：合并目标
	// @Geeeeeker 0 张、@shuangji66 2 张）。官方目录本身 355 应用里只有
	// 25 个自研应用有官方 poster（面板 API 实测），其余第三方官方应用
	// 平台不提供预览——同名社区条目的 preview_urls 是唯一可借数据。
	// 规则：无预览的官方卡 ← 精确同名（预览最多的社区条目）；否则
	// 归一化同名（大小写/分隔符漂移，如 OpenList~Openlist）且显示名
	// 一致才借，防归一化碰撞误配。
	borrowOfficialPreviews(out)

	// 本地兜底：不属于任何源（源里查不到）的已装应用，
	// 从本机 FPK 包缓存目录的 manifest 读简介/归属（不走源、不走网络）。
	// 全量索引后台渐进构建，随后请求即可取到（与官方详情回填同款渐进式）。
	fpkLocalInstance.EnsureIndex()
	for i := range out {
		ai := &out[i]
		if !ai.Installed || ai.Description != "" {
			continue
		}
		if info, ok := fpkLocalInstance.Lookup(ai.AppName); ok && info.Desc != "" {
			ai.Description = info.Desc
			if ai.Maintainer == "" {
				ai.Maintainer = info.Maintainer
			}
			if ai.MaintainerURL == "" {
				ai.MaintainerURL = info.MaintainerURL
			}
			if ai.Distributor == "" {
				ai.Distributor = info.Distributor
			}
			if ai.DistributorURL == "" {
				ai.DistributorURL = info.DistributorURL
			}
		}
	}

	// GitHub Release 资产下载量：第三方源目录按规范不统计下载量，
	// 但 FPK 挂在 GitHub Releases 上——Release 资产 download_count 是
	// 真实全网下载次数（GHStats 后台 30 分钟一轮同步，ETag/限流感知）。
	// 官方应用已有面板全局统计，不覆盖。
	if s.GHStats != nil {
		for i := range out {
			ai := &out[i]
			if ai.DownloadCount != nil || ai.ReleaseURL == "" {
				continue
			}
			if o, r, asset, ok := source.ParseGhReleaseURL(ai.ReleaseURL); ok {
				total, current, found := s.GHStats.LookupAppTotal(o, r, asset)
				if found && total > 0 {
					dl := total
					ai.DownloadCount = &dl
					ai.DownloadScope = "github"
					// 0.6.511：累计已剔除本机测速探针流量；把剔除量一并下发，
					// 详情页显示「已排除 N 次」保持透明。
					if ex := s.GHStats.LookupAppProbeExcluded(o, r, asset); ex > 0 {
						e := ex
						ai.DownloadExcluded = &e
					}
					if current > 0 {
						cur := current
						ai.DownloadCurrent = &cur
					}
				} else if current > 0 {
					// 累计缺失（旧缓存/资产改名）：至少保留当前版本口径，
					// 不让卡片回退成「本机 1 次」。
					cur := current
					ai.DownloadCurrent = &cur
					ai.DownloadScope = "github_current"
				}
			}
		}
		// 安装包大小兜底（0.6.336）：源索引不声明 size 时（conversun 的
		// apps.json 全 175 条都没有 size 字段），用同一个 Release 资产的
		// size 补——已有 size（源声明 / 包级解析）优先，绝不被覆盖。
		for i := range out {
			ai := &out[i]
			if ai.SizeBytes > 0 || ai.ReleaseURL == "" {
				continue
			}
			if o, r, asset, ok := source.ParseGhReleaseURL(ai.ReleaseURL); ok {
				if n, ok := s.GHStats.LookupSize(o, r, asset); ok && n > 0 {
					ai.SizeBytes = n
				}
			}
		}
	}
	// 本机安装次数（下载量展示回退链：源/Release 都无下载量时）。
	// 已安装的应用本机至少装过一次 → 下限 1，避免「装过但不显示任何数字」。
	for i := range out {
		n := s.cfg().LocalInstalls[out[i].AppName]
		if out[i].Installed && n < 1 {
			n = 1
		}
		if n > 0 {
			out[i].LocalInstalls = n
		}
	}

	// 已装规范条目：每个已装应用（appname）只保留一个代表「实际下载的那个」
	// 的条目，其余同名条目（其他源的包并未下载）降级为未装状态。
	// 0.6.174：传入平台升级目标版本表，规范条目识别优先命中真实来源源，
	// 更新判定只认同一源作者（规范卡自身来源）的最新版本。
	upgVer := make(map[string]string, len(byName))
	for n, ia := range byName {
		if ia.UpgradeInfo != nil && ia.UpgradeInfo.Version != "" {
			upgVer[n] = ia.UpgradeInfo.Version
		}
	}
	refreshInstalledFacts(s.InstalledMeta, byName)
	markInstalledCanonicalWith(out, upgVer, &canonicalPlatformCtx{installed: byName, ledger: s.Attr, meta: s.InstalledMeta})

	// 应用溯源（0.6.326）：派生 UpstreamSource/Repo/Version/URL（搬运上游判定）。
	// 必须在 applyDedupPolicy 之前、且必须在这里——appsResponse 列表瘦身会
	// 剥掉 ReleaseURL，之后再算就没有比较依据了。
	s.applyUpstreamLineage(out)

	// 本源仓库属性（0.6.326f）：SourceIsFork / SourceDisabled —— 与上游判定
	// 独立（ReleaseURL 为空的卡也要算），供详情页「禁用fork源」按钮。
	s.applySourceLineage(out)

	// 0.6.351（方案 A）：脚本同步（非 fork）镜像仓溯源兜底——内容指纹。
	// 必须在 applyUpstreamLineage 之后（只补尚未有上游的卡、不覆盖正确溯源）、
	// applyDedupPolicy 之前（ReleaseURL/Sha256 仍在，且列表瘦身尚未剥字段）。
	s.applyMirrorFingerprint(out)

	// 真源优先（0.6.611 / B-DEDUP-TRUESOURCE）：必须在溯源字段算完之后、
	// applyDedupPolicy 之前——把「已装搬运卡」的安装态迁回同版本真源卡，
	// 否则去重档下真源卡会被 dedupRepClass 阶梯永久隐藏。
	preferTrueSourceCanonical(out)
	// 2026-12-11：列表卡也带 install_conflict（此前仅详情有），让网格一键
	// 安装同样走「跨源覆盖」确认框，堵住官方卡静默降级覆盖社区安装。
	fillListInstallConflicts(out)

	// 详情页信息行兜底（0.6.337）：官网 + 架构两条纯内存补齐（见 detail_fallback_337.go）。
	applyDetailFallback(out)

	// 更新目标（0.6.326x 单轴化）：update_policy 四档互斥
	// strict / origin / lineage / upstream（强制上游）。必须在
	// markInstalledCanonical 之后（规范卡/降级卡已定）、applyPlatformUpgrades
	// 之前（平台信号随后 OR）、applyPlatformUpdateAuthority 之前（平台跟踪
	// 应用由它收敛，双重保险）、applyIgnoredUpdates 之前（用户忽略更新仍能压住）。
	// upstream 档 =「严格 base + 上游纠正」——原先独立的 auto_correct 开关已并入
	// 同一轴，不会再出现「严格 + 自动纠正」这种一个开关静默旁路另一个的组合。
	// resolveUpdateTargetSelection 返回本轮真正被纠正到上游的应用（upstream
	// 档之外恒空）——仅供锁外异步通知用，判定逻辑零变化。
	corrected := resolveUpdateTargetSelection(out, s.cfg().UpdatePolicy, s.cfg().AutoCorrect, byName)

	// 平台权威更新信号（daemon upgradeInfo，与应用中心 UI 同源），
	// 补齐目录版本滞后漏掉的「有更新」。
	applyPlatformUpgrades(out, byName)

	// 平台更新权威收敛（0.6.257）：appcenter 跟踪的应用（platformUpdateAuthorityTracked：
	// source=official，或非 manualInstall 的 sourceID）更新判定完全交给 daemon
	// 权威——官方目录断连时社区同名条目的更高版本不得冒充平台应用的更新目标。
	// 手动 FPK（含带 sourceID 的 manualInstall）保留社区源更新。必须放在
	// applyPlatformUpgrades 之后（尊重 daemon 真升级目标）、applyIgnoredUpdates
	// 之前（被忽略应用仍由后者统一抑制）。
	applyPlatformUpdateAuthority(out, byName)

	// 忽略更新（0.6.181）：必须放在 applyPlatformUpgrades 之后，
	// 否则平台信号会把被忽略应用的 HasUpdate 再 OR 回来。
	applyIgnoredUpdates(out, s.cfg().UpdateIgnored)

	// 智能自动归类：原始标签/空值 → 前端 8 分类（标签映射 + 关键词兜底），
	// 让「AI/媒体自动化/下载传输/网络工具/浏览器」等分类有内容可筛。
	classifyAll(out)

	// 确定性排序：显示名相同（同名应用不去重后的多源条目）时按源/appname/key
	// 逐级定序。Map 遍历顺序随机，若只按显示名排序，同名条目每次构建都会换位，
	// 响应字节漂移 → /api/apps 的 ETag 永远变化、304 重校验失效。
	sort.Slice(out, func(i, j int) bool {
		if out[i].DisplayName != out[j].DisplayName {
			return out[i].DisplayName < out[j].DisplayName
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].AppName < out[j].AppName
	})

	// 去重展示层（0.6.312 B2）：在确定性排序之后（代表卡阶梯的「slice
	// 顺序」步要稳定）；只标 Hidden + 填同名组信息，不改版本/更新判定。
	applyDedupPolicy(out, s.cfg().DedupPolicy)

	// 应用级禁用（0.6.326）：必须最末——applyDedupPolicy 会写 Hidden，
	// 在其后置位才不被覆盖。
	applyHiddenApps(out, s.cfg().HiddenApps)

	// 远端下架黑名单（2026-11-22；P1-4 起改为**保留并打标**）：命中条目的卡
	// 不再从列表删除（含已装卡），而是写 blacklisted/blacklist_reason/
	// blacklist_notice/blacklist_since 并清掉「有更新」类标记——前端据此灰卡 +
	// 「已下架」角标 + 原因浮层，安装/更新入口由动作闸在后端拦截。
	// 放在最末：前面的版本/更新判定/去重/禁用互不干扰（本步只会在命中时
	// 复制一份切片并改这 4 个展示字段 + 3 个更新标记）。
	out = s.annotateBlacklisted(out)

	// 溯源纠正通知（0.6.326 通知批次）：目录构建是热路径（可被并发触发、
	// 且调用方可能持锁）——通知一律锁外异步跑，不阻塞构建；事件自带去重表
	//（同一应用×目标版本只推一次），并发重复构建最多多做一次判定。
	if len(corrected) > 0 {
		go s.notifyUpstreamCorrected(corrected)
	}
	return out
}

// mergeOfficialCards 官方应用中心目录**独立成卡**（0.6.336 C 方案）。
//
// 旧行为（≤0.6.335，0.6.312 B3/F7 引入）：官方条目并入「第一个同名卡」并把
// 那张卡的 Source 改写成 fnos-official。后果——社区源那张卡被吞掉：
// fnos-store 175 条里 22 条不可见（按源徽章筛选只剩 153），全目录共 80 条
// 社区卡被吞；且「谁被吞」取决于源列表顺序（同一情形不同源结果不同）。
//
// 新契约：官方条目不再改写/吞并任何社区卡，而是自建一张 fnos-official 卡；
// 同名社区卡原样保留（源徽章、版本、安装通道各自自洽——官方卡走面板通道，
// 社区卡走 FPK 通道）。官方卡缺简介时可从**同版本**同名社区卡回填
// （面板 app/list 不带描述，详情回填是异步的，回填完成前不能空白）；
// 0.6.659 起身份字段（开发者/发布者）不再从社区卡借——同名不同源常是别人的
// fork，借身份会把发行者串到官方目录卡上。
// 官方卡按 appname 复用 daemon 安装态，供 markInstalledCanonical 选为已装
// 代表卡（该函数优先官方卡），社区同名卡随即降级为未装。
//
// 性能：官方条目按 appname 建 map，O(官方 + 目录)。
func mergeOfficialCards(out []AppInfo, official []AppInfo, byName map[string]platform.InstalledApp) []AppInfo {
	offIdx := make(map[string]int, len(official))
	for i := range out {
		if out[i].Source != OfficialSourceID {
			continue
		}
		if _, ok := offIdx[out[i].AppName]; !ok {
			offIdx[out[i].AppName] = i
		}
	}
	// 无源卡索引（已装但任何源都查不到 → Source==""）：这类卡**没有社区源
	// 可保留**，官方条目仍按旧口径吸收进去（改写 Source 为官方、补元数据），
	// 否则会多出一张同名的空源卡 + 一张官方卡（实测 21 个系统应用/已装应用）。
	noSrcIdx := make(map[string]int, 8)
	for i := range out {
		if out[i].Source != "" {
			continue
		}
		if _, ok := noSrcIdx[out[i].AppName]; !ok {
			noSrcIdx[out[i].AppName] = i
		}
	}

	// 社区卡捐赠者（0.6.659）：**只借描述，且必须同版本**。
	// 身份字段（maintainer/developer/distributor 及其 URL）一律不借——同名
	// 不同源常常是别人的 fork 或同名的另一个应用，借过来就把别人的发行者
	// 身份挂到官方目录卡上（magpie 实测：官方卡写着 Blue-Mink 发行）。
	// 描述同理：老版本卡的简介不能冒充新版本，只有 donor 版本与官方目录版本
	// 严格相等时才可借（donor 必须带版本）。
	offVer := make(map[string]string, len(official))
	for i := range official {
		if _, ok := offVer[official[i].AppName]; !ok {
			offVer[official[i].AppName] = official[i].LatestVersion
		}
	}
	type donor struct {
		desc, ver string
	}
	donors := make(map[string]*donor, len(official))
	for i := range out {
		e := &out[i]
		if e.Source == "" || e.Source == OfficialSourceID || e.Description == "" {
			continue
		}
		d := donors[e.AppName]
		if d == nil {
			d = &donor{}
			donors[e.AppName] = d
		}
		if d.desc == "" {
			d.desc, d.ver = e.Description, e.LatestVersion
			continue
		}
		// 已有候选时优先换成与官方目录版本一致的那张（不看谁字段更全）。
		if !strictVersionEqual(d.ver, offVer[e.AppName]) && strictVersionEqual(e.LatestVersion, offVer[e.AppName]) {
			d.desc, d.ver = e.Description, e.LatestVersion
		}
	}
	for _, oa := range official {
		if idx, ok := offIdx[oa.AppName]; ok {
			// 官方目录重名条目（正常不该出现）：只补空字段，不再造卡
			e := &out[idx]
			if e.DisplayName == "" {
				e.DisplayName = oa.DisplayName
			}
			if e.IconURL == "" {
				e.IconURL = oa.IconURL
			}
			if e.Category == "" {
				e.Category = oa.Category
			}
			if e.AppType == "" {
				e.AppType = oa.AppType
			}
			if e.DownloadCount == nil {
				e.DownloadCount = oa.DownloadCount
				if oa.DownloadCount != nil {
					e.DownloadScope = "official"
				}
			}
			if e.Installed && oa.LatestVersion != "" {
				// 已装官方应用：更新目标只认官方目录版本（社区同名条目的
				// 更高版本不得冒充官方更新，0.6.56 规则）。
				applyOfficialUpdateForInstalled(e, oa)
			} else if e.LatestVersion == "" {
				e.LatestVersion = oa.LatestVersion
			}
			continue
		}
		if idx, ok := noSrcIdx[oa.AppName]; ok {
			// 已装但无源（系统应用/源被删）：官方条目直接吸收该卡，
			// 改写 Source 为官方并补齐官方元数据（保留已装状态）。
			e := &out[idx]
			e.Source = OfficialSourceID
			e.Key = oa.Key
			e.Category = oa.Category
			e.AppType = oa.AppType
			if oa.DownloadCount != nil {
				e.DownloadCount = oa.DownloadCount
				e.DownloadScope = "official"
			}
			if e.Installed && oa.LatestVersion != "" {
				applyOfficialUpdateForInstalled(e, oa)
			} else if e.LatestVersion == "" {
				e.LatestVersion = oa.LatestVersion
			}
			if e.Description == "" {
				e.Description = oa.Description
			}
			if oa.Maintainer != "" {
				e.Maintainer = oa.Maintainer
				if oa.MaintainerURL != "" {
					e.MaintainerURL = oa.MaintainerURL
				}
			}
			if oa.Distributor != "" {
				e.Distributor = oa.Distributor
				if oa.DistributorURL != "" {
					e.DistributorURL = oa.DistributorURL
				}
			}
			offIdx[oa.AppName] = idx
			delete(noSrcIdx, oa.AppName)
			continue
		}
		out = append(out, oa)
		i := len(out) - 1
		offIdx[oa.AppName] = i
		if ia, ok := byName[oa.AppName]; ok {
			fillInstalled(&out[i], ia)
		}
	}
	// 社区元数据回填（append 之后，官方卡才在 out 里）：只回填描述，且
	// donor 版本必须与官方卡当前最新版本严格相等（0.6.659）。身份字段不借。
	for i := range out {
		e := &out[i]
		if e.Source != OfficialSourceID || e.Description != "" {
			continue
		}
		d := donors[e.AppName]
		if d == nil || d.desc == "" {
			continue
		}
		if !strictVersionEqual(d.ver, e.LatestVersion) {
			continue
		}
		e.Description = d.desc
	}
	return out
}

var changelogVerRe = regexp.MustCompile(`^(\d+(?:\.\d+)+(?:[A-Za-z0-9.\-]*)?)\s*[:：]\s*(.+)$`)

// parseChangelogEntries 把 FnDepot 顶层 changelog 拼接串解析为版本化条目（最新在前）。
// 约定格式：「1.20.16: 说明；1.20.15: 说明；…」——版本段以「数字.数字[:：]」开头，
// 不带版本前缀的片段并入前一条（如「当前仅发布 x86 版」）。
// releases[最新版本].changelog 更干净，存在时覆盖对应条目。
// 整串都没有版本前缀时：releases 有有效文本 ⇒ 只回 releases 的版本条目
// （丢弃裸文本条目——0.6.326 B 方案，杜绝「无版本重复条目」）；releases 无
// ⇒ 退回单条（版本=最新版本）。
func parseChangelogEntries(raw, latest string, rel map[string]string) []ChangelogEntry {
	raw = strings.TrimSpace(raw)
	if raw == "" && len(rel) == 0 {
		return nil
	}
	var entries []ChangelogEntry
	anyVersioned := false
	if raw != "" {
		for _, seg := range strings.Split(raw, "；") {
			seg = strings.TrimSpace(seg)
			seg = strings.TrimSuffix(seg, "；")
			seg = strings.TrimSpace(seg)
			if seg == "" {
				continue
			}
			if m := changelogVerRe.FindStringSubmatch(seg); m != nil {
				anyVersioned = true
				entries = append(entries, ChangelogEntry{Version: m[1], Text: strings.TrimSpace(m[2])})
			} else if len(entries) > 0 {
				entries[len(entries)-1].Text += "；" + seg
			} else {
				entries = append(entries, ChangelogEntry{Text: seg})
			}
		}
	}
	if !anyVersioned {
		if len(rel) > 0 {
			// 0.6.326（B 方案·治本）：顶层串一个版本前缀都没有 ⇒ 它只是 releases
			// 那几段说明的「另一种写法」，releases 才是权威 → 必须**丢弃**前面由
			// 裸文本生成的 Version:"" 条目。否则该空版本条目会混进列表（UI 对
			// 无版本条目不渲染版本徽章，只留 1px 占位）→ 视觉上「挂」在别的版本
			// 条目下面（0.6.325 用户实抓：0.6.322 下面冒出 325 的日志）。
			prev := entries
			entries = entries[:0] // 丢弃裸文本条目；下面 append 复用同一底层数组
			for ver, t := range rel {
				if t = strings.TrimSpace(t); t != "" {
					entries = append(entries, ChangelogEntry{Version: ver, Text: t})
				}
			}
			if len(entries) == 0 {
				// releases 全为空文本：退回裸文本条目（不丢信息；prev 未被覆写）
				entries = prev
			} else {
				sort.SliceStable(entries, func(i, j int) bool {
					return compareVersions(entries[i].Version, entries[j].Version) > 0
				})
			}
		} else {
			entries = []ChangelogEntry{{Version: latest, Text: raw}}
		}
		return entries
	}
	// releases 里最新版说明更干净 → 覆盖/补首位
	if t := strings.TrimSpace(rel[latest]); t != "" {
		replaced := false
		for i := range entries {
			if compareVersions(entries[i].Version, latest) == 0 {
				entries[i].Text = t
				replaced = true
				break
			}
		}
		if !replaced {
			entries = append([]ChangelogEntry{{Version: latest, Text: t}}, entries...)
		}
	}
	return entries
}

// toAppInfo 把源元数据映射为前端契约。
func toAppInfo(a *source.App, sameNameCount int) AppInfo {
	appType := "native"
	if v := a.IsDocker; v == "1" || strings.EqualFold(v, "true") {
		appType = "docker"
	}
	sizeBytes := a.SizeBytes
	if sizeBytes <= 0 {
		sizeBytes = parseSizeBytes(a.SizeMB)
	}
	dlCount := a.DownloadCount
	ai := AppInfo{
		Key:            source.KeyOfCounted(a, sameNameCount),
		AppName:        a.Name,
		DisplayName:    a.DisplayName,
		Description:    a.Desc,
		LatestVersion:  a.Version,
		ReleaseURL:     a.DownloadURL,
		ReleaseNotes:   a.Changelog,
		Homepage:       a.HomePage,
		BugReportURL:   a.BugReportURL,
		IconURL:        a.IconURL,
		UpdatedAt:      a.UpdatedAt,
		AppType:        appType,
		Category:       mapCategory(a.Labels),
		Source:         a.Source,
		Maintainer:     a.Author,
		MaintainerURL:  a.AuthorURL,
		Distributor:    a.Distributor,
		Changelog:      a.Changelog,
		SizeBytes:      sizeBytes,
		ServicePort:    parseInt(a.ServicePort),
		InstallType:    a.InstallType,
		FirstReleaseAt: a.FirstReleaseAt,
		DescHTML:       a.DescHTML,
		License:        a.License,
		MinFnos:        a.MinFnos,
		Wizard:         a.Wizard,
		Sha256:         a.Sha256,
		Arch:           a.Arch,
		Archs:          a.Archs,
		PreviewCount:   len(a.PreviewURLs),
		PreviewURLs:    a.PreviewURLs,
		HasReadme:      a.ReadmeURL != "",
		Platform:       "fnos",
	}
	if dlCount > 0 {
		ai.DownloadCount = &dlCount
		ai.DownloadScope = "source"
	}
	// 0.6.312 B3/F7+F8：ChangelogEntries 不再每次目录重建（5s TTL 热路径）
	// 逐卡正则解析——源同步时预解析一次（detailStoreSink 写入详情磁盘层，
	// 同时把 changelog 全文/releases 明细移出常驻内存），详情对话框打开
	// 时由 appDetail 懒载回填。
	return ai
}

// borrowOfficialPreviews 给无预览图的官方卡从同名社区条目借预览图。
// 社区条目保留原样（用户仍可从任意源安装），只把预览 URL 集合（指向
// 社区源仓库的截图，内容是应用界面，与源无关）复制到官方卡上。
func borrowOfficialPreviews(out []AppInfo) {
	normName := func(s string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(s) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	// 收集捐赠者：非官方、有预览的条目；同名可能有多张（不同版本/不同源），
	// 先按名字收成列表，取用时再按版本过滤。
	byExact := make(map[string][]*AppInfo)
	byNorm := make(map[string][]*AppInfo)
	for i := range out {
		e := &out[i]
		if e.Source == OfficialSourceID || e.PreviewCount == 0 {
			continue
		}
		byExact[e.AppName] = append(byExact[e.AppName], e)
		byNorm[normName(e.AppName)] = append(byNorm[normName(e.AppName)], e)
	}
	// pick 在候选里挑与目标卡**同版本**且预览最多的一张（0.6.659）。
	// 预览图是应用界面，跨版本借图会把旧界面（甚至同名另一个应用的界面）
	// 挂到新版本卡上——实测 48 张官方卡有预览，其中 28 张借自不同版本。
	pick := func(cands []*AppInfo, target *AppInfo) *AppInfo {
		var best *AppInfo
		for _, c := range cands {
			if !strictVersionEqual(c.LatestVersion, target.LatestVersion) {
				continue
			}
			if best == nil || c.PreviewCount > best.PreviewCount {
				best = c
			}
		}
		return best
	}
	for i := range out {
		e := &out[i]
		if e.Source != OfficialSourceID || e.PreviewCount > 0 {
			continue
		}
		donor := pick(byExact[e.AppName], e)
		if donor == nil {
			// 归一名字回退：仍要求显示名一致（避免把同名但不同应用当捐赠者）
			var cands []*AppInfo
			for _, c := range byNorm[normName(e.AppName)] {
				if strings.EqualFold(c.DisplayName, e.DisplayName) {
					cands = append(cands, c)
				}
			}
			donor = pick(cands, e)
		}
		if donor == nil {
			continue
		}
		e.PreviewCount = donor.PreviewCount
		e.PreviewURLs = donor.PreviewURLs
	}
}

// mapCategory 把 FnDepot labels（"工具，网络" / 数组）映射到前端分类键
// （与 New Store mapFndepotCategory 一致，未匹配返回空）。
func mapCategory(labels string) string {
	labels = strings.ReplaceAll(strings.TrimSpace(labels), "，", ",")
	parts := strings.Split(labels, ",")
	if len(parts) == 0 {
		return ""
	}
	// 0.6.656：先扫**全部标签**里的领域特异项（数据库/监控/通讯/容器/安防），
	// 不再让首个标签「编程开发」「工具」「系统工具」把整库应用吞进开发工具。
	// 典型：MySQL8 的标签是「编程开发,数据库」，旧逻辑首标签即定 devtools。
	for _, p := range parts {
		if c, ok := specificLabelCategory[strings.TrimSpace(p)]; ok {
			return c
		}
	}
	switch strings.TrimSpace(parts[0]) {
	case "影音娱乐", "娱乐", "影音", "音乐", "视频":
		return "media"
	case "游戏地带", "游戏":
		return "game"
	case "AI赋能", "AI", "ai":
		return "ai"
	case "编程开发":
		// 0.6.657：不再直接定案——phpMyAdmin/fn-adminer 这类「编程开发」标签的
		// 数据库客户端要交给评分判 database；无信号时仍由 labelCategoryMap 兜底 devtools。
		return "编程开发"
	case "硬件驱动":
		return "driver"
	case "智能智控":
		return "lifestyle"
	case "生活服务", "教育学习", "教育":
		return "content"
	}
	// 0.6.656：「工具/系统工具/系统/安全」不再一律算开发工具——透传原文，
	// 由 classifyAll 先按关键词判领域，仍判不出再落「实用效率」兜底。
	// 未收录的标签（网络/下载/浏览器/实用效率…）同样透传。
	return strings.TrimSpace(parts[0])
}

// fillInstalled 合并 daemon 安装状态（状态、web 入口、版本比较）。
func fillInstalled(ai *AppInfo, ia platform.InstalledApp) {
	ai.Installed = true
	ai.InstalledVersion = ia.Version
	ai.InstalledFPKVer = ia.Version
	if ai.LatestVersion == "" {
		ai.LatestVersion = ia.Version
	}
	ai.Status = ia.Status
	ai.StartStop = &ia.IsStartStop
	ai.Uninstallable = &ia.IsUninstall
	// 0.6.337：真实安装位置（/volN/@appcenter/<app> 或 /var/apps/<app>）。
	// 目录扫描带 1 分钟缓存，仅对已装应用查（≤ 几十个），成本可忽略。
	if loc := installLocCache.lookup(ia.AppName); loc.Path != "" {
		ai.InstallVolume = loc.Volume
		ai.InstallPath = loc.Path
	}

	// Web 入口：iframe 类型多为面板网关路径（/app/xxx 或 /cgi/xxx，无端口），
	// url 类型是应用自有服务端口；也可能 iframe 带端口（kspeeder:5003 等）。
	// daemon 不下发主机（=当前访问主机），协议/端口/path 结构化透传，
	// 完整 URL 由前端 appWebUrl 按当前访问上下文重建（http/https/fn 壳）。
	switch ia.Web.Type {
	case "iframe":
		ai.WebOnWebUI = true
		ai.WebProtocol = ia.Web.Proto
		ai.WebPort = ia.Web.Port
		ai.WebPath = ia.Web.Path
	case "url":
		ai.WebOnWebUI = false
		ai.WebProtocol = ia.Web.Proto
		ai.WebPort = ia.Web.Port
		ai.WebPath = ia.Web.Path
	default:
		if ia.Web.URL != "" {
			ai.WebURL = ia.Web.URL
		}
	}
	ai.WebServiceName = ia.ServiceName

	// 源版本高于已装版本 → 可更新
	if ai.LatestVersion != "" && ia.Version != "" && ai.LatestVersion != ia.Version {
		ai.HasUpdate = compareVersions(ai.LatestVersion, ia.Version) > 0
		ai.AvailableVersion = ai.LatestVersion
	}
}

// applyIgnoredUpdates 忽略更新（0.6.181）：config.UpdateIgnored 中已装应用
// 抑制更新信号（HasUpdate=false，更新角标/计数/自动更新/摘要通知全部
// 自动排除）并置 UpdateIgnored=true（行卡/详情页「已忽略」徽章 + 「取消
// 忽略」入口）。AvailableVersion 保留——发现页「忽略更新」列表要展示
// 旧→新版本。忽略集合跨构建稳定（源自 config，非网络数据）→ 不造成
// /api/apps ETag 漂移。
func applyIgnoredUpdates(out []AppInfo, ignored []string) {
	if len(ignored) == 0 {
		return
	}
	set := make(map[string]bool, len(ignored))
	for _, n := range ignored {
		set[n] = true
	}
	for i := range out {
		a := &out[i]
		if a.Installed && set[a.AppName] {
			a.UpdateIgnored = true
			// 0.6.197：确有更新被压住（HasUpdate 刚由版本比较置真）才标
			// Pending——dock「有更新」列表含它（带已忽略标记）；已最新
			// 的忽略 app 不进列表。
			if a.HasUpdate {
				a.UpdateIgnoredPending = true
			}
			a.HasUpdate = false
		}
	}
}

// parseSizeBytes 把 "12.3" MB 字符串转成字节（解析失败返回 0）。
// 源目录的 size 字段是十进制 MB（1e6）：实测 daidai "19.31" 对应 19,306,068B
// （差 3.9KB），按 MiB 解释会偏 ~0.9MB。
func parseSizeBytes(mb string) int64 {
	mb = strings.TrimSpace(mb)
	if mb == "" {
		return 0
	}
	if v, err := strconv.ParseFloat(mb, 64); err == nil {
		return int64(v * 1000 * 1000)
	}
	return 0
}

func parseInt(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// applyOfficialUpdateForInstalled 已装官方应用的更新判定规则：
// 卡片即官方应用，更新目标只认官方目录版本，key 校正为官方 key。
// 社区源同名条目的更高版本不构成「更新」——官方应用中心不显示更新时
// Moo 也不能显示，更不能用社区包冒充官方应用的更新目标（实测
// nodejs_v22/python312 等 5 个官方应用被社区同名条目污染出假更新）。
// key 校正为官方 key 后，更新/安装/卸载走面板 cloud 通道，防止社区 key
// 把「更新」路由到社区同名包的 FPK 安装。
func applyOfficialUpdateForInstalled(e *AppInfo, oa AppInfo) {
	e.Key = oa.Key
	e.LatestVersion = oa.LatestVersion
	e.HasUpdate = e.InstalledVersion != "" &&
		compareVersions(oa.LatestVersion, e.InstalledVersion) > 0
	if e.HasUpdate {
		e.AvailableVersion = oa.LatestVersion
	} else {
		e.AvailableVersion = ""
	}
}

// applyPlatformUpgrades 用平台 daemon 的 upgradeInfo 补齐已装应用的权威
// 更新信号（与应用中心 UI「更新」角标同一数据源）。面板目录 app/list 的
// version 字段可能滞后于平台实际可升级版本（实测 trim.preview：目录
// 0.1.16 vs 升级目标 0.2.4，仅凭目录版本比较会永久漏掉更新，「有更新」
// 列表不显示而应用中心显示）。
//
// 只 OR 平台信号、不覆盖既有判定：平台未报更新时保持 0.6.59 规则
// （官方卡只认官方目录版本、社区卡跨源最高版本），避免假更新；平台报的
// 目标版本与既有 AvailableVersion 取高者。
//
// 社区卡上的平台目标必须可执行：官方通道要求平台安装记录带 sourceID
// （UpgradeCloudWithScope 硬性要求），所以没有 sourceID / 目标不高于已装
// 时不得把平台目标写到社区卡（否则卡片显示可更新、点击却 409）。带 sourceID
// 的平台目标在 appUpdateSSE 会按目标来源转走官方通道，与卡片展示保持一致。
func applyPlatformUpgrades(out []AppInfo, byName map[string]platform.InstalledApp) {
	for i := range out {
		a := &out[i]
		if !a.Installed {
			continue
		}
		ia, ok := byName[a.AppName]
		if !ok || ia.UpgradeInfo == nil || strings.TrimSpace(ia.UpgradeInfo.Version) == "" {
			continue
		}
		uv := strings.TrimSpace(ia.UpgradeInfo.Version)
		if uv == "" {
			continue
		}
		if a.Source != OfficialSourceID {
			var usable bool
			uv, usable = platformUpgradeTarget(ia)
			if !usable {
				continue
			}
		}
		applied := false
		if a.AvailableVersion == "" || compareVersions(uv, a.AvailableVersion) > 0 {
			a.HasUpdate = true
			a.AvailableVersion = uv
			applied = true
		}
		if a.LatestVersion == "" || compareVersions(uv, a.LatestVersion) > 0 {
			a.LatestVersion = uv
		}
		// 社区卡仅在平台目标真正成为展示目标时借用官方更新说明；源条目
		// 自己的目标胜出时不得混入官方 changeLog。
		if a.Source == OfficialSourceID || applied {
			if cl := normalizePlatformChangelog(ia.UpgradeInfo.ChangeLog); cl != "" {
				if a.Changelog == "" {
					a.Changelog = cl
				}
				if a.ReleaseNotes == "" {
					a.ReleaseNotes = cl
				}
			}
		}
	}
}

// platformUpgradeTarget 返回社区卡可执行的平台官方升级目标。
// 条件：安装记录带 sourceID（官方云通道必需）、upgradeInfo 版本有效且
// 确实高于已装版本。不满足时返回 false，调用方按社区源自身更新判定。
func platformUpgradeTarget(ia platform.InstalledApp) (string, bool) {
	if strings.TrimSpace(ia.SourceID) == "" {
		return "", false
	}
	if ia.UpgradeInfo == nil {
		return "", false
	}
	uv := strings.TrimSpace(ia.UpgradeInfo.Version)
	if uv == "" || strings.TrimSpace(ia.Version) == "" {
		return "", false
	}
	if compareVersions(uv, ia.Version) <= 0 {
		return "", false
	}
	return uv, true
}

// platformUpdateAuthorityTracked 报告 appcenter daemon 是否负责该已装应用的
// 更新判定。与归属裁决的 platformTracked 分开：manualInstall 的第三方 FPK
// 即使平台记录带 sourceID（2026-12-20 yochacha 实证：moo-mate 源装 0.1.9，
// 平台记录 sourceID=1854 且无 upgradeInfo），appcenter 也不会提供升级目标，
// 应保留 Moo 源目录的更新；source=official 仍交给平台权威。
func platformUpdateAuthorityTracked(ia platform.InstalledApp) bool {
	if strings.EqualFold(strings.TrimSpace(ia.Source), "official") {
		return true
	}
	return strings.TrimSpace(ia.SourceID) != "" && !ia.ManualInstall
}

// applyPlatformUpdateAuthority 平台（appcenter daemon）更新权威收敛
// （0.6.257，扩展 0.6.256 的 applyOfficialAuthority）。
//
// 背景：Moo 的社区源（Moo 级源管理器：shuangji66/LI1223081906/Blue-Mink 等
// FnDepot 源）与 appcenter 的源是**两套系统**。官方/平台应用（nodejs_v22、
// 1Panel、python312、git、java-21-openjdk…）即使从第三方源安装，其「有更新」
// 也应以 appcenter daemon 的权威信号（upgradeInfo，与应用中心 UI 同源）为准——
// 社区同名条目（shuangji66 nodejs_v22 22.23.2 等）不得冒充平台应用的更新目标。
// 0.6.256 只覆盖了 daemon source=official；但实测这些官方应用多从第三方源
// 安装（daemon source=thirdparty），故 0.6.257 扩展到所有 **appcenter 跟踪**
// 的应用。
//
// 判别「appcenter 跟踪」：platformUpdateAuthorityTracked（source=official，或
// 非 manualInstall 的 sourceID）。手动 FPK 安装（manualInstall，包括平台记录
// 仍带 sourceID 的情况，如 yochacha）appcenter 不提供升级目标 → 保留 Moo 社区
// 源的同作者更新；平台若给出 upgradeInfo，上游 applyPlatformUpgrades 已先 OR 进来。
//
// 收敛规则（对 appcenter 跟踪的应用）：
//   - 官方目录可达（条目已被标 OfficialSourceID）→ applyOfficialUpdateForInstalled /
//     applyPlatformUpgrades 已按官方通道收敛，本函数跳过；
//   - 官方目录断连（非官方卡）→ appcenter 跟踪的应用仍以 daemon 权威为准：
//     有可执行的 upgradeInfo（带 sourceID 且高于已装）则目标强制为 daemon 版本，
//     appUpdateSSE 会据此转官方通道；无则清除社区版本驱动的假更新，bogus 高的
//     LatestVersion 回落已装版本。
func applyPlatformUpdateAuthority(out []AppInfo, byName map[string]platform.InstalledApp) {
	for i := range out {
		a := &out[i]
		if !a.Installed {
			continue
		}
		ia, ok := byName[a.AppName]
		if !ok {
			continue
		}
		if !platformUpdateAuthorityTracked(ia) {
			// 手动 FPK：appcenter 不负责更新判定，保留 Moo 社区源更新
			continue
		}
		if a.Source == OfficialSourceID {
			// 官方目录可达，applyOfficialUpdateForInstalled / applyPlatformUpgrades 已收敛
			continue
		}
		if uv, ok := platformUpgradeTarget(ia); ok {
			a.HasUpdate = true
			a.AvailableVersion = uv
			if a.LatestVersion == "" || compareVersions(uv, a.LatestVersion) > 0 {
				a.LatestVersion = uv
			}
			if cl := normalizePlatformChangelog(ia.UpgradeInfo.ChangeLog); cl != "" {
				if a.Changelog == "" {
					a.Changelog = cl
				}
				if a.ReleaseNotes == "" {
					a.ReleaseNotes = cl
				}
			}
			continue
		}
		// 无可执行的平台升级目标：社区同名版本不构成更新，清除假更新
		a.HasUpdate = false
		a.AvailableVersion = ""
		if a.InstalledVersion != "" && compareVersions(a.LatestVersion, a.InstalledVersion) > 0 {
			a.LatestVersion = a.InstalledVersion
		}
	}
}

// normalizePlatformChangelog 把平台 changeLog 的 <br/> 换行转成纯文本换行
// （前端 ChangelogList 纯文本渲染；应用中心 UI 的 HTML 渲染是它的逆操作）。
func normalizePlatformChangelog(s string) string {
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br>", "\n")
	return strings.TrimSpace(s)
}

// compareVersions 比较版本号：>0 a 更高，<0 a 更低，0 相等或不可比。
// 0.6.330：唯一实现 = internal/source.CompareVersion（见 version.go 的解析规则：
// 数字修订号 `-N`、预发布 rc/beta 递增与「预发布 < 正式版」、段数零填充、
// `+build` 忽略、`latest-…` 这类标签串视为不可比）。这里只做薄封装，
// 目录判定与安装守卫从此共用同一口径，不再出现「徽章与守卫打架」。
func compareVersions(a, b string) int { return source.CompareVersion(a, b) }

// splitVer 把版本串投影成**数字段**（供 comparableVersion 判断「是否可解析」）。
// 注意：0.6.330 起它不再参与大小比较——排序/更新判定统一走
// internal/source.CompareVersion；此处保留仅为兼容既有可解析性契约。
func splitVer(v string) []string {
	v = strings.ToLower(strings.TrimSpace(v))
	// 0.6.326k（F7=K3）：剥前导 `v`。否则 compareVersions("2.5.0","v1.9.0") 的第 0
	// 段是 "2" vs "v1"（一个数字一个不是）→ 落入字符串分支 → '2'(0x32) < 'v'(0x76)
	// =「2.5.0 更低」，v 前缀版本被系统性低估（更新判定、自动纠正、去重排序全会
	// 受影响）。FPK manifest / 索引里的版本常带 v 前缀，必须两口径同值。
	v = strings.TrimPrefix(v, "v")
	// 0.6.330：fnOS/Debian 式**数字修订号** `-N`（1.13.0-1、3.12.4-11）必须参与比较，
	// 转成第 4 段。此前被下面的 `-` 截断规则整段丢弃 → `1.13.0-1` 剥成 `1.13.0`
	// 与已装判等（实测 wb2api：源 1.13.0-1、已装 1.13.0，has_update=false，徽章不亮），
	// 而安装管道用的是 internal/source 的 versionLess（把 `-1` 当修订后缀）→
	// IsNewer("1.13.0-1","1.13.0")=true —— 两套比较器结论相反：点了能装，但不给点。
	// 非数字后缀（`-x86`、`-panel` 等）维持原有「整段忽略」行为，不制造假更新。
	v = expandNumericRevision(v)
	for _, sep := range []string{"-rc", "_rc", "-beta", "-alpha", "-"} {
		if i := strings.Index(v, sep); i > 0 {
			v = v[:i]
		}
	}
	// 0.6.326y（G4）：剥完预发布标记之后，把 `_` 也当分段符。Java 系版本
	//（1.8.0_492）此前整串判「不可解析」（comparableVersion=false）→ 上游版本
	// 不显示 + 自动纠正静默跳过；同处比较器还会把 1.8.0_99 vs 1.8.0_100 退化成
	// 字符串比较（"0_99" > "0_100"）而判反。`_rc` 已在上面按预发布剥掉，行为不变。
	return strings.Split(strings.ReplaceAll(v, "_", "."), ".")
}

// expandNumericRevision 把「尾部纯数字修订后缀」`-N` 变成第 4 段（1.13.0-1 → 1.13.0.1）。
// 只认最后一段且后缀全为数字的情形：`-rc1`/`-beta`/`-x86` 等一律原样返回，
// 交给 splitVer 既有的预发布/忽略规则处理，避免把分支名/架构名当版本号。
func expandNumericRevision(v string) string {
	i := strings.LastIndex(v, "-")
	if i <= 0 || i == len(v)-1 {
		return v
	}
	for _, c := range v[i+1:] {
		if c < '0' || c > '9' {
			return v
		}
	}
	return v[:i] + "." + v[i+1:]
}

// markInstalledCanonical 已装规范条目（就地修改）：每个已装应用（appname）
// 只保留一个代表「实际下载的那个」的条目，其余同名条目（其他源的包并未
// 下载）降级为未装状态——否则「已安装」列表会把一个装过的应用显示成 N 张
// 同名卡片（实测 golang x9 / MySQL8 x5），且没下载的卡也顶着已装状态。
// 规范条目选择：①官方条目（官方合并恰好把一个条目标为官方源，与卡片
// 徽章一致）②与平台升级目标版本一致的条目（平台只对登记源报升级，
// 最可能的真实来源，0.6.174 新增）③源版本与已装版本一致的条目
// （最可能的包来源）④顺序首个（调用方保证传入顺序确定性，输出 ETag 稳定）。
//
// 更新判定（0.6.174 用户定稿）：已装应用的更新目标只认「同一源作者的最新
// 版本」——即规范卡自身来源的 LatestVersion + 平台 upgradeInfo。其他源
// 作者发布的同名更高版本不构成更新（此前为对齐 fndepot 采用组内最高版本
// 作更新目标，会造成「A 作者装的应用提示更新到 B 作者的版本」，已废弃）。
// 官方卡不适用本规则——只认官方目录版本（0.6.56 规则，官方合并已先行处理）。
// 前端零改动：已安装 tab 按 installed 过滤自动只剩规范条目；「全部」列表
// 同名条目照旧显示（未装形态，可点装/更新）。
func markInstalledCanonical(out []AppInfo, upgVer map[string]string) {
	markInstalledCanonicalWith(out, upgVer, nil)
}

// markInstalledCanonicalWith 归属裁决（2026-12-11）：ctx 非 nil 时先按平台事实
// 与证据选规范卡；ctx 为 nil 时保持 0.6.652 及更早的旧阶梯（单测/兼容路径）。
func markInstalledCanonicalWith(out []AppInfo, upgVer map[string]string, ctx *canonicalPlatformCtx) {
	type grp struct {
		name string
		idxs []int
	}
	var groups []grp
	gi := map[string]int{}
	for i := range out {
		if !out[i].Installed {
			continue
		}
		nm := out[i].AppName
		if j, ok := gi[nm]; ok {
			groups[j].idxs = append(groups[j].idxs, i)
		} else {
			gi[nm] = len(groups)
			groups = append(groups, grp{nm, []int{i}})
		}
	}
	for _, g := range groups {
		if len(g.idxs) == 1 {
			continue
		}
		pick := g.idxs[0]
		officialIdx := -1
		for _, j := range g.idxs {
			if out[j].Source == OfficialSourceID {
				pick = j
				officialIdx = j
				break
			}
		}
		reason := ""
		cand := g.idxs
		var ia platform.InstalledApp
		seen := false
		if ctx != nil {
			ia, seen = ctx.installed[g.name]
			// 0.6.669（2026-12-14 S4 实锤）：平台已声明「手动安装」且组内有
			// 非官方卡 → 官方卡不参与已装代表候选。官方目录卡自身也带
			// distributor（如 new-api 的官方条目 writer/author 同为 Blue-Mink），
			// 版本命中或作者平票时会把已装代表留在官方卡上；平台既然记为
			// manualInstall，就必然不是官方通道装的 → 宁可落到社区卡，不回官方。
			if seen && ia.ManualInstall && !platformTracked(ia) && officialIdx >= 0 {
				arch := localArch()
				non := make([]int, 0, len(g.idxs)-1)
				for _, j := range g.idxs {
					if j != officialIdx && installableForArch(&out[j], arch) {
						non = append(non, j)
					}
				}
				if len(non) > 0 {
					cand = non
					pick = non[0]
					officialIdx = -1
				}
			}
			tracked := seen && platformTracked(ia)
			switch {
			case tracked:
				if officialIdx >= 0 {
					reason = "platform"
				}
			case officialIdx >= 0:
				// 平台未登记但组内有官方卡：只有证据足够强才翻到真实来源卡
				// （magpie 类），证据不唯一一律不动（宁可漏改不可错改）。
				if j, r := evidenceCanonicalPick(out, cand, g.name, out[g.idxs[0]].InstalledVersion, ctx.ledger, ctx.meta); j >= 0 {
					pick = j
					reason = r
				} else {
					reason = r
				}
			}
		}
		// 证据缺失且平台标注 manualInstall：明确标记「不臆造来源」，同时留日志，
		// 不再静默回退官方卡（2026-12-14，new-api 实锤）。
		if reason == "" && out[pick].Source == OfficialSourceID && seen && ia.ManualInstall && ia.Version != "" {
			reason = "no-evidence"
			noteNoEvidence(g.name, ia.Version)
		}
		if out[pick].Source != OfficialSourceID && (reason == "" || reason == "ambiguous") {
			picked := false
			// ② 平台升级目标版本命中组内唯一条目 → 真实来源
			// （平台只对登记的来源源报升级；命中即跳过 ③，
			// 防止其他源恰好同版本误夺）
			if uv := upgVer[g.name]; uv != "" {
				for _, j := range cand {
					if out[j].LatestVersion == uv {
						pick = j
						picked = true
						break
					}
				}
			}
			// ③ 源版本与已装版本一致 → 最可能的包来源
			if !picked {
				iv := out[pick].InstalledVersion
				for _, j := range cand {
					if iv != "" && out[j].LatestVersion == iv {
						pick = j
						picked = true
						break
					}
				}
			}
			// ④ 0.6.670：源已领先已装版本（版本号对不上）→ 用已装 manifest 的
			// 作者证据（distributor 优先，缺省 maintainer）选唯一同作者且不早于
			// 已装版本的卡；找不到/多张同作者一律不动（宁可漏改不可错改）。
			// 实测 fnmedia-ext：装 1.4.21（manifest 仅 maintainer=yujian0815），
			// 源刷新到 1.4.22 后旧逻辑退回组内第一张卡（alexwcy123 1.4.19）。
			if !picked && ctx != nil {
				if d := manifestDistributorFor(g.name, out[pick].InstalledVersion, ctx.meta); d != "" {
					archEv := localArch()
					var hits []int
					for _, j := range cand {
						if !cardAuthorMatches(&out[j], d) || !installableForArch(&out[j], archEv) {
							continue
						}
						if !versionNotOlder(out[j].LatestVersion, out[pick].InstalledVersion) {
							continue
						}
						hits = append(hits, j)
					}
					if len(hits) == 1 {
						pick = hits[0]
						reason = "distributor"
						picked = true
					}
				}
			}
		}
		if reason != "" {
			out[pick].Attribution = reason
		}
		// 0.6.174：不再采用组内最高版本作更新目标——更新只认规范卡自身
		// 来源（同一源作者）的 LatestVersion（fillInstalled 已按自身
		// 版本判定 HasUpdate），平台 upgradeInfo 在 markInstalledCanonical
		// 之后由 applyPlatformUpgrades 再 OR 进来。其他作者的同名新版
		// 留在「全部」列表里作为独立未装卡，不污染更新判定。
		for _, j := range g.idxs {
			if j == pick {
				continue
			}
			a := &out[j]
			a.Installed = false
			a.InstalledVersion = ""
			a.InstalledFPKVer = ""
			a.Status = ""
			a.StartStop = nil
			a.Uninstallable = nil
			a.HasUpdate = false
			a.AvailableVersion = ""
			// 0.6.337：降级卡不再代表本机安装态，安装位置也必须清掉
			// （否则未装卡会显示「存储空间 1 · /vol1」）。
			a.InstallVolume = 0
			a.InstallPath = ""
		}
	}
}

// releaseOrigin 把 download_url 归一成发布来源仓库「owner/repo」（0.6.272）。
// 覆盖 GitHub 直链 / raw / jsDelivr gh 路径，并容忍 gh-proxy 类前缀
// （https://proxy/https://raw.githubusercontent.com/… —— 正则在完整 URL
// 里找首个匹配主机段即可）；大小写归一（同一仓库在 URL 里常出现
// FnDepot / Fndepot 两种写法）。非 GitHub 系返回 ""（无证据，保守）。
var releaseOriginPatterns = []*regexp.Regexp{
	regexp.MustCompile(`github\.com/([^/]+)/([^/#?]+)`),
	regexp.MustCompile(`raw\.githubusercontent\.com/([^/]+)/([^/#?]+)`),
	regexp.MustCompile(`cdn\.jsdelivr\.net/gh/([^/]+)/@?([^/#?]+)`),
}

func releaseOrigin(url string) string {
	for _, re := range releaseOriginPatterns {
		if m := re.FindStringSubmatch(url); m != nil {
			owner, repo := m[1], m[2]
			// 0.6.326k（F1=B1）：jsDelivr `gh/owner/repo@ref/path` 形态的 `@ref`
			// 不属于仓库名——不剥掉会得到 "owner/repo@main"：详情页链到 404、
			// 永远匹配不上源列表（upstream_source 恒空、自动纠正失效），且同一
			// 仓库的 GitHub 形态卡与 jsDelivr 形态卡被当成不同宗（跨源更新与
			// 去重同时失效）。GitHub 直链形态不含 `@`，无副作用。
			repo, _, _ = strings.Cut(repo, "@")
			if repo == "" {
				continue
			}
			return strings.ToLower(owner) + "/" + strings.ToLower(repo)
		}
	}
	return ""
}

// resolveUpdateTargetSelection 已装应用更新目标的单一裁决入口（0.6.326x 单轴化）。
//
// update_policy 五档（互斥，取代原「三档策略 + 独立 auto_correct 开关」）：
//   - ""/strict = 只认安装源自身最新（0.6.174 默认，零变化）；
//   - auto     = 自动（推荐）：按应用来源自动判断——搬运应用跟随上游原作者
//     （同 upstream 纠正），其余按 lineage 允许同仓库/同作者的新版本；
//   - origin   = 同一发布仓库（download_url 归一 owner/repo）的新版也算；
//   - lineage  = origin 之外 maintainer / distributor 相等也算同宗；
//   - upstream = 强制上游：已装的搬运上游应用改用上游原作者版本，其余按 strict。
//
// 调用顺序契约（buildCatalog）：本函数产出更新目标后，applyPlatformUpgrades
// （平台信号 OR）→ applyPlatformUpdateAuthority（平台跟踪应用收敛）→
// applyIgnoredUpdates（用户忽略更新压住）。
//
// 兼容：0.6.326 的独立开关 auto_correct 若为 true（旧配置文件 / 旧客户端），
// 等价于 upstream 档（策略值本身优先，仅当不是 upstream 时提升）。
// 返回本轮**真正被纠正到上游**的应用明细（upstream / auto 档才可能非空；其它档返回
// nil）——调用方（buildCatalog）锁外异步推 upstream_corrected 通知用，不参与
// 任何判定。
func resolveUpdateTargetSelection(out []AppInfo, policy string, autoCorrect bool, byName map[string]platform.InstalledApp) []upstreamCorrection {
	pol := orStrict(policy)
	if autoCorrect && pol != "upstream" && pol != "auto" {
		pol = "upstream"
	}
	if pol == "auto" {
		// 自动：先按同宗（同仓库/同作者）给目标，再把「有上游血缘」的搬运应用
		// 纠正到上游原作者版本（上游版本更新时才覆盖，逻辑同 upstream 档）。
		applyLineageUpdates(out, "lineage", byName)
		return applyUpstreamCorrection(out, byName, true)
	}
	if pol == "upstream" {
		// 严格 base：applyLineageUpdates 对 strict 是空操作，故不调用；
		// 只跑上游纠正（仅对「有 upstream 血缘」的搬运应用生效）。
		return applyUpstreamCorrection(out, byName, true)
	}
	applyLineageUpdates(out, pol, byName)
	return nil
}

// applyLineageUpdates 跨源更新策略（0.6.272，设置页「严格/同源/同宗」）：
// update_policy=origin/lineage 时，已装应用同名组里的「同宗」卡片可以
// 提供更新目标；strict / "" = 空操作（保持 0.6.174 行为）。
//
// 否决（命中则该卡不参与，防跨作者/跨应用误更新）：
//   - 显示名不同 → 同名不同应用（如「三体甜甜圈」vs「赛博甜甜圈」）；
//   - 双方 maintainer 均非空且明显不同、distributor 也不相等 → 不同作者。
//
// 同宗证据（命中任一即视为同一发布谱系）：
//   - origin 策略：releaseOrigin(download_url) 相同（同一发布仓库）；
//   - lineage 策略：origin 相同，或 maintainer 相等，或 distributor 相等。
//
// 平台跟踪应用（sourceID 非空 / source=official）整体跳过：更新判定归
// daemon 权威（0.6.257，applyPlatformUpdateAuthority 在下游收敛）。
//
// 更新目标 = 规范卡自身来源最新版（fillInstalled 已判，可能为空）与同宗卡
// 中高于已装版本的最高者；目标来自跨源卡时 ReleaseURL/说明等跟随该卡
// （否则「更新」会下载规范卡自己的旧包），并记 UpdateFromSource 供
// UI/通知展示「来自 XX 源」。按 slice 顺序遍历、同版本先者胜 →
// 输出确定性，ETag 稳定。
func applyLineageUpdates(out []AppInfo, policy string, byName map[string]platform.InstalledApp) {
	if policy != "origin" && policy != "lineage" {
		return
	}
	type grp struct {
		canon    int
		siblings []int
	}
	var groups []grp
	gi := map[string]int{}
	for i := range out {
		j, ok := gi[out[i].AppName]
		if !ok {
			j = len(groups)
			gi[out[i].AppName] = j
			groups = append(groups, grp{canon: -1})
		}
		if out[i].Installed {
			groups[j].canon = i // 至多一个（markInstalledCanonical 已保证）
		} else {
			groups[j].siblings = append(groups[j].siblings, i)
		}
	}
	for _, g := range groups {
		if g.canon < 0 || len(g.siblings) == 0 {
			continue
		}
		name := out[g.canon].AppName
		if ia, ok := byName[name]; ok && platformUpdateAuthorityTracked(ia) {
			continue // 平台权威（0.6.257），不收社区更新
		}
		c := &out[g.canon]
		// 0.6.593（与 applyUpstreamCorrection 同一条用户实报）：官方规范卡只按
		// 官方源版本判定更新，不接收同宗跨源目标 —— 官方 key 的更新动作走
		// 应用中心通道，跨源目标落在这张卡上一定失败。
		if c.Source == OfficialSourceID {
			continue
		}
		if c.InstalledVersion == "" {
			continue
		}
		bestVer := c.AvailableVersion // 基线 = 规范卡自身来源的更新目标（可能为空）
		bestIdx := -1
		for _, j := range g.siblings {
			s := &out[j]
			if s.Source == OfficialSourceID || s.LatestVersion == "" {
				continue
			}
			// 否决 1：显示名不同 → 不同应用
			if c.DisplayName != "" && s.DisplayName != "" &&
				!strings.EqualFold(strings.TrimSpace(c.DisplayName), strings.TrimSpace(s.DisplayName)) {
				continue
			}
			// 否决 2：maintainer 明显不同且 distributor 不救
			if c.Maintainer != "" && s.Maintainer != "" &&
				!strings.EqualFold(c.Maintainer, s.Maintainer) &&
				!(c.Distributor != "" && s.Distributor != "" && strings.EqualFold(c.Distributor, s.Distributor)) {
				continue
			}
			// 同宗证据
			ok := false
			if policy == "lineage" {
				ok = c.Maintainer != "" && s.Maintainer != "" &&
					strings.EqualFold(c.Maintainer, s.Maintainer)
				if !ok {
					ok = c.Distributor != "" && s.Distributor != "" &&
						strings.EqualFold(c.Distributor, s.Distributor)
				}
			}
			if !ok {
				o1 := releaseOrigin(c.ReleaseURL)
				ok = o1 != "" && o1 == releaseOrigin(s.ReleaseURL)
			}
			if !ok {
				continue
			}
			if compareVersions(s.LatestVersion, c.InstalledVersion) <= 0 {
				continue // 不比已装新
			}
			if bestVer == "" || compareVersions(s.LatestVersion, bestVer) > 0 {
				bestVer = s.LatestVersion
				bestIdx = j
			}
		}
		if bestIdx < 0 {
			continue // 无跨源同宗新版（含 strict 语义不变的情形）
		}
		s := &out[bestIdx]
		c.HasUpdate = true
		c.AvailableVersion = bestVer
		c.UpdateFromSource = s.Source
		// 下载目标跟随同宗卡（版本/包/校验和/说明），防下错旧包
		c.ReleaseURL = s.ReleaseURL
		c.ReleaseNotes = s.ReleaseNotes
		c.SizeBytes = s.SizeBytes
		c.Sha256 = s.Sha256
		c.UpdatedAt = s.UpdatedAt
		c.DownloadCount = s.DownloadCount
		c.DownloadCurrent = s.DownloadCurrent
		c.DownloadScope = s.DownloadScope
		c.DownloadExcluded = s.DownloadExcluded
	}
}

// ────────────────────────────────────────────────────────────────────────
// 去重展示层（0.6.312 B2 引入；0.6.575 两档化：默认 / 去重，值 all/one）
//
// 硬约束：
//   - 只并展示身份，不并版本/更新判定：Hidden 卡的 LatestVersion/HasUpdate
//     仍在数据层照常计算，更新角标/忽略更新/平台权威全不受影响；
//   - 按精确 appname 分组（不做大小写/分隔符归一——那是两个 FPK）；
//   - 已装规范卡（markInstalledCanonical 的 Installed 卡）永不隐藏；
//   - 代表卡承载 SameName/SameNameCount（候选表数据源）；按 key 的详情
//     不受 Hidden 影响（显式引用逃生门）。
//
// all 档（默认）：一张都不隐藏（代表卡仍按阶梯选出，作同名候选表宿主）。
// one 档（去重）：每个 appname 只留一张代表卡，其余 Hidden。
// 旧 merge 档（标准）已取消：读写两侧归一为 one（config.NormalizeDedupPolicy）。
//
// 代表卡阶梯（0.6.575 起插入「溯源级」）：
//
//	① 已装规范卡 → ② 官方目录卡 → ③ 本机可装且非搬运 → ④ 本机可装且搬运
//	→ ⑤ 本机不可装且非搬运 → ⑥ 本机不可装且搬运
//	→ ⑦ 最高版本 → ⑧ 下载量 → ⑨ slice 顺序（= 源顺序，确定性，ETag 稳定）。
//
// 溯源级（③④/⑤⑥ 的区分）是本次修复的核心：此前 fork/搬运卡只要版本顶得住
// 就一定赢，真实项目源被 Hidden（实测 453 个多卡组里 75 组如此）。搬运证据 =
// UpstreamRepo != ""（0.6.326 已算好）；**不用** SourceIsFork 降级（整仓 fork
// 源里的作者二创会被误伤，且实测 2 组会顶出更旧/同 owner 的卡）。
// 可装性排在搬运标识之前：宁可显示能装的搬运卡，也不显示本机装不上的真实卡。
func applyDedupPolicy(out []AppInfo, policy string) (oneVisible int) {
	policy = config.NormalizeDedupPolicy(policy)
	groupIdx := map[string][]int{}
	var groupNames []string
	for i := range out {
		n := out[i].AppName
		if n == "" {
			continue
		}
		if _, ok := groupIdx[n]; !ok {
			groupNames = append(groupNames, n)
		}
		groupIdx[n] = append(groupIdx[n], i)
	}
	arch := localArch()

	for _, n := range groupNames {
		idxs := groupIdx[n]
		if len(idxs) == 1 {
			oneVisible++
			out[idxs[0]].Hidden = false
			continue
		}
		oneVisible++

		// ── 阶梯选代表 ──
		better := func(cur, cand *AppInfo) bool { // cand 是否优于 cur
			cn, dn := dedupRepClass(cur, arch), dedupRepClass(cand, arch)
			if cn != dn {
				return dn < cn
			}
			cv, dv := cur.LatestVersion, cand.LatestVersion
			if cv != dv {
				if cv == "" {
					return true
				}
				if dv == "" {
					return false
				}
				return compareVersions(dv, cv) > 0
			}
			cc, dc := 0, 0
			if cur.DownloadCount != nil {
				cc = *cur.DownloadCount
			}
			if cand.DownloadCount != nil {
				dc = *cand.DownloadCount
			}
			return dc > cc
		}
		oneRep := idxs[0]
		for _, j := range idxs[1:] {
			if better(&out[oneRep], &out[j]) {
				oneRep = j
			}
		}

		// ── 隐藏判定（两档：all 不隐藏 / one 只留阶梯代表卡）──
		// 分组口径 = 精确 appname（fnOS 的安装身份）。同名不同应用属源数据错误，
		// 仍按「一把卡」去重；详情按 key 可达，候选表能看全组（含隐藏卡）。
		repSet := map[int]bool{}
		if policy == "one" {
			repSet[oneRep] = true
		}
		// all 档：repSet 空 = 不隐藏（oneRep 仍作候选表宿主）

		// ── 同名组信息（候选表 + 角标）：宿主 = 阶梯代表卡 ──
		entries := make([]SameNameEntry, 0, len(idxs))
		for _, j := range idxs {
			e := sameNameEntryOf(&out[j])
			e.IsRep = j == oneRep
			entries = append(entries, e)
		}
		markSameNameUpstream(entries)
		out[oneRep].SameNameCount = len(idxs)
		out[oneRep].SameName = entries
		for _, j := range idxs {
			if len(repSet) > 0 && !repSet[j] {
				out[j].Hidden = true
			}
		}
	}

	// 大小写同名变体（D3，0.6.579）：**只写展示计数**，不参与上面的分组/隐藏/
	// 计数——本函数返回的 oneVisible 与 out[j].Hidden 与改动前逐字一致。
	// 为什么不做合并：52 组里 49 张新隐藏卡是真实项目卡，且 minesweeper /
	// terminal 两组是**不同应用**撞名（见 _audit_0578/BATCH3_D3_AUDIT.md）。
	applySameNameCaseVariants(out)
	return oneVisible
}

// sameNameCIKey 大小写不敏感分组键（D3）。取 ToLower 作桶键（对 fnOS 的
// ASCII appname 与 strings.EqualFold 等价）；桶内再逐对 EqualFold 复核，
// Unicode 简单折叠的边缘写法（如 ſ/s）宁可少提示也不误合并。
func sameNameCIKey(name string) string { return strings.ToLower(name) }

// applySameNameCaseVariants 填 SameNameCICount（D3「只提示不合并」）。
//
// 口径：对每张卡，统计「同桶内 appname 大小写不敏感相同、**字面不同**」的
// 其它卡数（同字面卡由 SameNameCount 表达，此处不重复计）。0 则留空不下发。
// 语义边界（硬约束，勿改）：不读不写 Hidden、不动 SameName/SameNameCount、
// 不影响 oneVisible —— 列表卡数量与 /api/dedup 计数完全不变。
func applySameNameCaseVariants(out []AppInfo) {
	if len(out) < 2 {
		return
	}
	buckets := make(map[string][]int, len(out))
	for i := range out {
		n := out[i].AppName
		if n == "" {
			continue
		}
		k := sameNameCIKey(n)
		buckets[k] = append(buckets[k], i)
	}
	for _, idxs := range buckets {
		if len(idxs) < 2 { // 桶内只有一张卡 ⇒ 无变体
			continue
		}
		for _, i := range idxs {
			ni := out[i].AppName
			n := 0
			for _, j := range idxs {
				if j == i || out[j].AppName == ni {
					continue
				}
				if strings.EqualFold(out[j].AppName, ni) {
					n++
				}
			}
			if n > 0 {
				out[i].SameNameCICount = n
			}
		}
	}
}

// sameNameEntryOf 组装一条同名候选表条目（含 0.6.575 溯源标注）。
// IsRep 由调用方按上下文填：列表代表卡（j == oneRep）vs 详情里当前可见卡（!Hidden）。
func sameNameEntryOf(a *AppInfo) SameNameEntry {
	return SameNameEntry{
		Key:          a.Key,
		Source:       a.Source,
		DisplayName:  a.DisplayName,
		Version:      a.LatestVersion,
		Arch:         a.Arch,
		Installed:    a.Installed,
		Origin:       releaseOrigin(a.ReleaseURL),
		Sha256:       a.Sha256,
		SourceIsFork: a.SourceIsFork,
		UpstreamRepo: a.UpstreamRepo,
	}
}

// markSameNameUpstream 组内「谁是谁的上游」：本条发布仓库 == 某兄弟条声明的
// upstream_repo。只在发布仓库可知时判定（Origin 取自 ReleaseURL；列表瘦身会剥
// ReleaseURL，故列表路径在 applyDedupPolicy 内调用，详情路径在目录缓存上调用）。
func markSameNameUpstream(entries []SameNameEntry) {
	markSameNameUpstreamPeers(entries, nil)
}

// markSameNameUpstreamPeers 同 markSameNameUpstream，但 peers 也作为「兄弟卡」
// 参与判定（只读 peers，不回写）。D3 的 same_name_ci 用它把精确同名组的卡一并
// 纳入比对，避免「上游卡在另一个字面组里」这种跨组标注丢失。
func markSameNameUpstreamPeers(entries, peers []SameNameEntry) {
	for x := range entries {
		o := entries[x].Origin
		if o == "" {
			continue
		}
		hit := false
		for y := range entries {
			if y == x || entries[y].UpstreamRepo == "" {
				continue
			}
			if strings.EqualFold(entries[y].UpstreamRepo, o) {
				hit = true
				break
			}
		}
		if !hit {
			for y := range peers {
				if peers[y].UpstreamRepo == "" {
					continue
				}
				if strings.EqualFold(peers[y].UpstreamRepo, o) {
					hit = true
					break
				}
			}
		}
		if hit {
			entries[x].IsUpstream = true
		}
	}
}

// dedupRepClass 代表卡阶梯等级（小者胜；0.6.575 起含「溯源级」）：
//
//	0 已装规范卡 / 1 官方目录卡 /
//	2 本机可装 + 非搬运 / 3 本机可装 + 搬运 /
//	4 本机不可装 + 非搬运 / 5 本机不可装 + 搬运。
//
// 可装 = archs 为空（未知，不否决）或含当前架构/all。
// 搬运 = UpstreamRepo != ""（0.6.326 溯源判定的既有证据）。**不看**
// SourceIsFork：整仓 fork 源里的作者二创不判搬运（0.6.326z2 交叉印证），把
// fork 当降级信号会误压它们（实测 agent2api / workbuddy2api 两组）。
func dedupRepClass(a *AppInfo, arch string) int {
	if a.Installed {
		return 0
	}
	if a.Source == OfficialSourceID {
		return 1
	}
	base := 2
	if !installableForArch(a, arch) {
		base = 4
	}
	if a.UpstreamRepo != "" {
		base++
	}
	return base
}

// installableForArch：本机架构能否安装该卡（源未声明架构视为可装）。
// 与 dedupRepClass 的阶梯共用同一判定，避免两处口径漂移。
func installableForArch(a *AppInfo, arch string) bool {
	if len(a.Archs) == 0 {
		return true
	}
	for _, x := range a.Archs {
		if x == arch || x == "all" {
			return true
		}
	}
	return false
}

// preferTrueSourceCanonical（0.6.611，B-DEDUP-TRUESOURCE）：
// markInstalledCanonical 只在「已装卡之间」裁决归属，且它跑在溯源之前——
// 已装卡本身是搬运包时（同 appname、同版本、包体一致的真源卡也在组内），
// dedupRepClass 阶梯「已装(0) > 可装非搬运(2)」会让搬运卡永远赢，
// 去重档下真源卡被 Hidden（用户实报「真源被顶掉」）。
// 这里补一档，把安装态迁给真源卡，仅当日志全部对得上：
//
//	· 当前规范卡是搬运卡（UpstreamRepo != ""）
//	· 组内存在真源卡（UpstreamRepo == ""，且未装）
//	· 版本一致（LatestVersion == 已装版本）
//	· 本机架构可装
//	· sha 兼容（两者都非空时必须相等；任一为空视为无法证伪，放行）
//
// 迁移后 dedup 代表卡即真源卡；更新通道同版本，无即时差异。
func preferTrueSourceCanonical(out []AppInfo) {
	arch := localArch()
	groups := make(map[string][]int, len(out))
	names := make([]string, 0, len(out))
	for i := range out {
		n := out[i].AppName
		if n == "" {
			continue
		}
		if _, ok := groups[n]; !ok {
			names = append(names, n)
		}
		groups[n] = append(groups[n], i)
	}
	sort.Strings(names) // 确定性：map 遍历序不进结果
	for _, n := range names {
		idxs := groups[n]
		if len(idxs) < 2 {
			continue
		}
		rep := -1
		for _, j := range idxs {
			if out[j].Installed {
				rep = j
				break
			}
		}
		if rep < 0 || out[rep].UpstreamRepo == "" {
			continue
		}
		iv := out[rep].InstalledVersion
		if iv == "" {
			continue
		}
		best := -1
		for _, j := range idxs {
			if j == rep {
				continue
			}
			c := &out[j]
			if c.Installed || c.UpstreamRepo != "" || c.LatestVersion != iv {
				continue
			}
			if !installableForArch(c, arch) {
				continue
			}
			if !shaCompatible(out[rep].Sha256, c.Sha256) {
				continue
			}
			// 多个候选真源卡时按 key 取最小（确定性）
			if best < 0 || c.Key < out[best].Key {
				best = j
			}
		}
		if best < 0 {
			continue
		}
		moveInstalledState(&out[rep], &out[best])
	}
}

// shaCompatible：包指纹兼容判定（空值 = 源未声明，不据此否决）。
func shaCompatible(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	return strings.EqualFold(a, b)
}

// moveInstalledState 把已装态（含 daemon 下发的运行态 / Web 入口）从 from 迁到 to；
// from 回到「未装卡」形态（与 markInstalledCanonical 降级清理同口径）。
func moveInstalledState(from, to *AppInfo) {
	to.Installed = true
	to.InstalledVersion = from.InstalledVersion
	to.InstalledFPKVer = from.InstalledFPKVer
	to.Status = from.Status
	to.StartStop = from.StartStop
	to.Uninstallable = from.Uninstallable
	to.InstallVolume = from.InstallVolume
	to.InstallPath = from.InstallPath
	to.WebProtocol = from.WebProtocol
	to.WebURL = from.WebURL
	to.WebPort = from.WebPort
	to.WebPath = from.WebPath
	to.WebOnWebUI = from.WebOnWebUI
	to.WebServiceName = from.WebServiceName
	to.HasUpdate = false
	to.AvailableVersion = ""

	from.Installed = false
	from.InstalledVersion = ""
	from.InstalledFPKVer = ""
	from.Status = ""
	from.StartStop = nil
	from.Uninstallable = nil
	from.HasUpdate = false
	from.AvailableVersion = ""
	from.InstallVolume = 0
	from.InstallPath = ""
}

// localArch 本机架构（fnpack 约定 x86/arm，同 source.currentArch 语义）。
func localArch() string {
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "arm" {
		return "arm"
	}
	return "x86"
}
