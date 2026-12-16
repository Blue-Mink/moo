package api

// 同名应用「已装规范卡」归属裁决（2026-12-11，magpie 冲突卡修复）。
// 原逻辑无条件「官方卡优先」，不看平台安装来源与版本证据：Moo 从社区源手动
// 安装的同名应用（平台 sourceID 为空）会被搬到官方卡，真实源卡看不到更新、
// 官方卡版本自相矛盾，跨源覆盖护栏也被旁路。
// 顺序：平台登记→官方卡；否则 账本 > 唯一版本匹配 > distributor 平票裁决；
// 仍不唯一则不翻（宁可漏改，不可错改）。

import (
	"strings"

	"moo/internal/attribution"
	"moo/internal/platform"
	"moo/internal/source"
)

// canonicalPlatformCtx 归属裁决所需的外部事实。nil = 无平台/账本信息（旧行为）。
type canonicalPlatformCtx struct {
	installed map[string]platform.InstalledApp
	ledger    *attribution.Ledger
	meta      *attribution.InstalledMeta
}

// platformTracked：应用中心登记的安装（官方目录/官方源），规范卡必须保持官方卡。
func platformTracked(ia platform.InstalledApp) bool {
	return strings.TrimSpace(ia.SourceID) != "" || strings.EqualFold(strings.TrimSpace(ia.Source), "official")
}

// strictVersionEqual：双方都可解析且相等（避免不可比版本返回 0 造成假相等）。
func strictVersionEqual(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	va, vb := source.ParseVersion(a), source.ParseVersion(b)
	return va.OK && vb.OK && source.CompareVersion(a, b) == 0
}

// evidenceCanonicalPick 按证据选一张卡；-1=不改（r 为 "" 或 "ambiguous"）。
func evidenceCanonicalPick(out []AppInfo, idxs []int, name, installed string, ledger *attribution.Ledger, meta *attribution.InstalledMeta) (int, string) {
	if strings.TrimSpace(installed) == "" {
		return -1, ""
	}
	arch := localArch()
	if ledger != nil {
		if e, ok := ledger.Lookup(name, installed); ok {
			for _, j := range idxs {
				if out[j].Source == e.Source && out[j].AppName == name && installableForArch(&out[j], arch) {
					return j, "ledger"
				}
			}
		}
	}
	var matches []int
	for _, j := range idxs {
		if strictVersionEqual(out[j].LatestVersion, installed) && installableForArch(&out[j], arch) {
			matches = append(matches, j)
		}
	}
	if len(matches) == 1 {
		return matches[0], "version"
	}
	d := manifestDistributorFor(name, installed, meta)
	if len(matches) > 1 {
		if d != "" {
			var hits []int
			for _, j := range matches {
				if cardAuthorMatches(&out[j], d) {
					hits = append(hits, j)
				}
			}
			if len(hits) == 1 {
				return hits[0], "distributor"
			}
		}
		return -1, "ambiguous"
	}
	// 源已领先已装版本（常见：装完源又发新版）→ 版本不再相等。此时用已装
	// manifest 的 distributor 找唯一同作者、且不早于已装版本的卡；找不到或
	// 多个同作者候选一律不翻（宁可漏改，不可错改）。
	if d != "" {
		var hits []int
		for _, j := range idxs {
			if !cardAuthorMatches(&out[j], d) || !installableForArch(&out[j], arch) {
				continue
			}
			if !versionNotOlder(out[j].LatestVersion, installed) {
				continue
			}
			hits = append(hits, j)
		}
		if len(hits) == 1 {
			return hits[0], "distributor"
		}
		if len(hits) > 1 {
			return -1, "ambiguous"
		}
	}
	return -1, ""
}

// manifestDistributorFor 包级变量便于单测注入（生产恒为 installedManifestDistributor）。
var manifestDistributorFor = installedManifestDistributor

// versionNotOlder：latest 可解析且 >= installed；任一侧不可比则不放行。
func versionNotOlder(latest, installed string) bool {
	if strings.TrimSpace(latest) == "" || strings.TrimSpace(installed) == "" {
		return false
	}
	if !source.ParseVersion(latest).OK || !source.ParseVersion(installed).OK {
		return false
	}
	return source.CompareVersion(latest, installed) >= 0
}

// installedManifestDistributor 读已装包 manifest（持久化事实优先），回退 FPK 缓存索引；拿不到返回空。
// 0.6.667：路径改为候选根目录（/var/apps 优先）——installLocCache 为「安装位置」优先
// @appcenter，而 manifest 实际只落在 /var/apps/<app>/（实测 50 个 @appcenter 目录仅 1 个带 manifest）。
func installedManifestDistributor(appName, installedVersion string, meta *attribution.InstalledMeta) string {
	if f, ok := installedFactsFor(meta, appName, installedVersion); ok {
		if f.Distributor != "" {
			return f.Distributor
		}
		// 0.6.670：manifest 常只写 maintainer（实测 fnmedia-ext 无 distributor，
		// maintainer=yujian0815）。源领先已装版本时版本号对不上，缺了这条作者
		// 证据就会退回「组内第一张卡」，把已装 1.4.21 归到 1.4.19 的别家卡上。
		if f.Maintainer != "" {
			return f.Maintainer
		}
	}
	if info, ok := fpkLocalInstance.Lookup(appName); ok && strings.TrimSpace(info.Distributor) != "" {
		return info.Distributor
	}
	return ""
}

// cardAuthorMatches：卡发行者字段与 manifest distributor 是否同一（忽略大小写/空白）。
func cardAuthorMatches(a *AppInfo, distributor string) bool {
	want := normalizeAuthorToken(distributor)
	if want == "" {
		return false
	}
	for _, cand := range []string{a.Distributor, a.Maintainer, a.Source} {
		if normalizeAuthorToken(cand) == want {
			return true
		}
	}
	return false
}

func normalizeAuthorToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "www.")
	s = strings.TrimSuffix(s, "/")
	return strings.Join(strings.Fields(s), "")
}
