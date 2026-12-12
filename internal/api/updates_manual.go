package api

// P1-1：手动更新队列（借鉴 FnDepot 的 /api/updates/manual-count）。
//
// 数据源 = 自动更新的「需人工处理」负缓存（auto_update_skips.json）：
//   wizard  —— 升级要先在界面确认必填项（12h）
//   blocked —— 平台标记自动更新失败/依赖占用（2h）
//   unknown —— 任务结果未知，大应用升级超预算但平台可能仍在跑（6h）
//   channel —— 平台不允许 FPK 升级通道（2h，**需连续两次命中**才计入）
//
// 这些应用自动通道跑不通，但用户仍需要看到「哪几个、为什么、什么时候可以
// 再试」。这里只做只读聚合；真正的更新仍走原有手动更新链路。

import (
	"net/http"
	"sort"
	"strings"

	"moo/internal/platform"
)

// listInstalledForManual 单测可替换（默认走平台 daemon）。
var listInstalledForManual = platform.ListInstalled

type manualUpdateItem struct {
	App         string `json:"app"`
	Version     string `json:"version"`
	Sha         string `json:"sha,omitempty"`
	Reason      string `json:"reason"`
	ReasonLabel string `json:"reason_label"`
	Until       string `json:"until"`
	Missing     string `json:"missing,omitempty"`
}

func manualReasonLabel(reason string) string {
	switch reason {
	case autoUpdateSkipReasonWizard:
		return "升级需先在界面确认向导"
	case autoUpdateSkipReasonUninstallWizard:
		// 0.6.612：平台要求先回答旧包的卸载向导（保留/删除应用数据），
		// 无人值守升级必失败（10392）；只能到应用中心点升级。
		return "需在应用中心确认卸载向导后升级"
	case autoUpdateSkipReasonBlocked:
		return "平台标记需人工处理（依赖占用等）"
	case autoUpdateSkipReasonUnknown:
		return "平台任务结果未知（可能仍在执行）"
	case autoUpdateSkipReasonChannel:
		// 平台不允许走 FPK 通道（10371）：只能到官方应用中心升级。
		return "该应用需在官方应用中心升级"
	default:
		return "需人工处理"
	}
}

// listManualUpdates GET /api/updates/manual（requireAdmin）
// 返回当前处于「需人工处理」静默期的应用清单，按到期时间升序（先解禁的在前）。
func (s *Server) listManualUpdates(w http.ResponseWriter, r *http.Request) {
	skips := s.autoUpdateSkips()
	// 0.6.664（用户实报：应用自动/手动更新完，「需手动处理」横幅还残留）：
	// 负缓存按「目标版本+sha」记 TTL（最长 12h），而**手动更新**（Moo 界面、
	// 官方应用中心、另一台设备）走不到自动通道里的 clearAutoUpdateWizardSkip。
	// 这里每次读取都用平台已装版本做一次真相核对：已装 >= 条目目标版本（或应用
	// 已不在已装列表）→ 该判定早已失效，直接从缓存删掉并落盘，不再展示。
	// 取不到已装列表（平台不可用）时保守放行：宁可多显示，不误删。
	if len(skips) > 0 {
		installed := map[string]string{}
		known := false
		if list, err := listInstalledForManual(r.Context()); err == nil {
			known = true
			for _, a := range list {
				installed[strings.ToLower(a.AppName)] = strings.TrimSpace(a.Version)
			}
		}
		if stale := staleSkipKeys(skips, installed, known); len(stale) > 0 {
			for _, k := range stale {
				delete(skips, k)
			}
			s.saveAutoUpdateSkips(skips)
		}
	}
	// 用户已「忽略更新」的应用不计入本队列（2026-11-27）：判定与目录构建期的
	// applyIgnoredUpdates 同源（config.UpdateIgnored 按 AppName 精确匹配），
	// 所以卡片显示「已忽略」时横幅数字必然同步减一。这里**不删**负缓存条目：
	// 取消忽略后条目仍有效，数字自动回来。
	var ignoredNames []string
	if c := s.cfg(); c != nil { // 单测构造的 Server 可能没有配置快照
		ignoredNames = c.UpdateIgnored
	}
	ignored := make(map[string]bool, len(ignoredNames))
	for _, n := range ignoredNames {
		ignored[n] = true
	}
	items := make([]manualUpdateItem, 0, len(skips))
	for _, e := range skips {
		if e.App == "" {
			continue
		}
		if ignored[e.App] {
			continue
		}
		// 下架黑名单闸：已停止分发的应用不该再出现在「需人工处理」队列里
		// 提示用户去更新（负缓存里可能还留着它过期前的判定）。本地队列拿不到
		// 源名，按应用名整名拦截。
		if _, hit := s.blacklistHitByAppName(e.App, e.Sha); hit {
			continue
		}
		// 0.6.578 批次 3a：channel 判定要连续两次命中才算数（见
		// autoUpdateSkipHit）。首轮只计数不拦，当然也不该在“需人工处理”横幅里
		// 告诉用户去应用中心升级——否则停下来的是一次误判。
		if e.Reason == autoUpdateSkipReasonChannel && e.Hits < 2 {
			continue
		}
		items = append(items, manualUpdateItem{
			App:         e.App,
			Version:     e.Version,
			Sha:         e.Sha,
			Reason:      e.Reason,
			ReasonLabel: manualReasonLabel(e.Reason),
			Until:       e.Until,
			Missing:     e.Missing,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Until != items[j].Until {
			return items[i].Until < items[j].Until
		}
		return items[i].App < items[j].App
	})
	writeJSON(w, map[string]any{"count": len(items), "items": items})
}

// staleSkipKeys 0.6.664：按平台已装版本找出「判定已失效」的负缓存 key。
//
// 已失效 = 应用已不在已装列表，或已装版本 >= 条目记录的目标版本（更新已完成，
// 不管是自动、手动点更新、还是去官方应用中心升的）。
// known=false（平台不可用）或已装版本为空串时一律不判失效——宁可横幅多留一会儿，
// 也不能因为读不到版本就清掉真正需要人工处理的条目。
func staleSkipKeys(skips map[string]autoUpdateSkipEntry, installed map[string]string, known bool) []string {
	if !known || len(skips) == 0 {
		return nil
	}
	out := make([]string, 0, 4)
	for k, e := range skips {
		if e.App == "" {
			out = append(out, k)
			continue
		}
		v, ok := installed[strings.ToLower(e.App)]
		if !ok {
			out = append(out, k) // 已卸载：不再需要提示去更新
			continue
		}
		if v == "" || e.Version == "" {
			continue // 版本不可比：保守保留
		}
		if compareVersions(v, e.Version) >= 0 {
			out = append(out, k)
		}
	}
	return out
}
