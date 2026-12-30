package main

import (
	"net/url"
	"strings"
)

// currentAssetNames 返回索引里该应用当前已记录的包文件名（primary + 多架构 + 候选链）。
func currentAssetNames(ia *indexedApp) []string {
	seen := make(map[string]bool, 4)
	var out []string
	add := func(raw string) {
		name := strings.TrimSpace(baseNameFromURL(raw))
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if !seen[key] {
			seen[key] = true
			out = append(out, name)
		}
	}
	add(ia.DownloadURL)
	for _, raw := range ia.DownloadURLs {
		add(raw)
	}
	for _, p := range ia.Packages {
		if p != nil {
			add(p.DownloadURL)
		}
	}
	return out
}

func baseNameFromURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, '?'); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if un, err := url.PathUnescape(s); err == nil {
		s = un
	}
	return s
}

// filterCandidatesUpToDate 0.2.79 元数据优先预检：
//   - 当前包里已有的同名文件（无冲突 sha）直接跳过，不下载；
//   - release tag 版本 <= 当前版本直接跳过（tag 版本可信）；
//   - sha256 与当前一致的候选直接跳过；
//   - 仓库文件名推导的不可靠版本只跳过「版本号完全相等」，其余保留，避免漏更新。
func filterCandidatesUpToDate(items []discoveredApp, ia *indexedApp) (keep []discoveredApp, knownLatest string) {
	curNames := make(map[string]bool)
	for _, n := range currentAssetNames(ia) {
		curNames[strings.ToLower(strings.TrimSpace(n))] = true
	}
	curSha := strings.ToLower(strings.TrimSpace(ia.Sha256))
	keep = make([]discoveredApp, 0, len(items))
	for _, d := range items {
		if d.Version != "" && (knownLatest == "" || versionGreater(d.Version, knownLatest)) {
			knownLatest = d.Version
		}
		sameName := curNames[strings.ToLower(strings.TrimSpace(d.Name))]
		if sameName {
			if d.VersionFromTag && ia.Version != "" && versionGreater(d.Version, ia.Version) {
				keep = append(keep, d)
				continue
			}
			continue
		}
		if d.Sha256 != "" && curSha != "" && strings.EqualFold(d.Sha256, curSha) {
			continue
		}
		if d.Version != "" && ia.Version != "" {
			// release tag 版本可信：同版本/旧版本一律跳过（含另一架构资产，摘要不同也不下载）；
			// 只有明确更高版本才进入下载核验。
			if d.VersionFromTag {
				if !versionGreater(d.Version, ia.Version) {
					continue
				}
				keep = append(keep, d)
				continue
			}
			if versionEqual(d.Version, ia.Version) {
				continue
			}
		}
		keep = append(keep, d)
	}
	return keep, knownLatest
}

func versionEqual(a, b string) bool {
	return !versionGreater(a, b) && !versionGreater(b, a)
}
