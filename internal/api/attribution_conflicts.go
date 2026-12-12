package api

import "strings"

// fillListInstallConflicts 把详情页才有的 install_conflict 也补到列表卡
// （2026-12-11）：列表卡一键安装此前绕过「跨源覆盖」确认框，官方卡向下覆盖
// 社区安装时可直接降级。只在「该 appname 有已装卡」时计算，成本 O(组大小)。
//
// 0.6.654：分组口径从「字面完全相同」扩到「大小写不敏感全组」（与 D3 的
// same_name_ci 一致）——否则 Magpie(bekafka) / 1Panel@fnos-official 这类
// 大小写变体卡点安装照样绕过确认框。
func fillListInstallConflicts(out []AppInfo) {
	for _, idxs := range sameNameFoldGroups(out) {
		installed := false
		for _, j := range idxs {
			if out[j].Installed {
				installed = true
				break
			}
		}
		if !installed {
			continue
		}
		entries := make([]SameNameEntry, 0, len(idxs))
		for _, j := range idxs {
			entries = append(entries, sameNameEntryOf(&out[j]))
		}
		for _, j := range idxs {
			if out[j].Installed {
				continue
			}
			out[j].InstallConflict = installConflictOf(&out[j], entries)
		}
	}
}

// sameNameFoldGroups 按「appname 大小写不敏感」把列表卡分组成「一次安装会
// 互相覆盖」的全组（字面同名 + 大小写变体）。与 applySameNameCaseVariants
// 的区别：那个只写展示计数、不合并；这里只用于冲突提示（仍然不改 Hidden、
// 不改 SameName/SameNameCount、不影响去重计数）。
//
// 桶键用 ToLower（对 fnOS 的 ASCII appname 与 EqualFold 等价），桶内再按
// literal 聚合、逐对 EqualFold 复核——Unicode 简单折叠（ß/SS、ſ/s）宁可
// 少提示，也不把两个不同的应用错并成一组。
func sameNameFoldGroups(out []AppInfo) [][]int {
	buckets := make(map[string][]int, len(out))
	for i := range out {
		n := out[i].AppName
		if n == "" {
			continue
		}
		k := sameNameCIKey(n)
		buckets[k] = append(buckets[k], i)
	}
	groups := make([][]int, 0, len(buckets))
	for _, idxs := range buckets {
		if len(idxs) < 2 {
			continue
		}
		type sub struct {
			name string
			idxs []int
		}
		subs := make([]sub, 0, 2)
		for _, i := range idxs {
			hit := -1
			for x := range subs {
				if strings.EqualFold(subs[x].name, out[i].AppName) {
					hit = x
					break
				}
			}
			if hit < 0 {
				subs = append(subs, sub{name: out[i].AppName, idxs: []int{i}})
				continue
			}
			subs[hit].idxs = append(subs[hit].idxs, i)
		}
		for _, sb := range subs {
			if len(sb.idxs) > 1 {
				groups = append(groups, sb.idxs)
			}
		}
	}
	return groups
}

// unionSameNameGroups 合并「字面同名」与「大小写变体」两组候选条目，仅用于
// 安装冲突判定（详情页）；展示字段仍分开发 SameName / SameNameCI。
func unionSameNameGroups(entries, ci []SameNameEntry) []SameNameEntry {
	if len(ci) == 0 {
		return entries
	}
	out := make([]SameNameEntry, 0, len(entries)+len(ci))
	out = append(out, entries...)
	out = append(out, ci...)
	return out
}

// applyDetailInstallConflict 详情页安装冲突（0.6.654）：把「字面同名组」与
// 「大小写变体组」合并后统一判定——两组分开下发（SameName / SameNameCI），
// 但点安装时的覆盖风险必须看全组。ci 为空时退化为 0.6.312 的旧行为。
func applyDetailInstallConflict(a *AppInfo, entries, ci []SameNameEntry) {
	a.InstallConflict = ""
	if g := unionSameNameGroups(entries, ci); len(g) > 1 {
		a.InstallConflict = installConflictOf(a, g)
	}
}
