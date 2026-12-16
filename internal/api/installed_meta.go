package api

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"moo/internal/attribution"
	"moo/internal/platform"
)

// manifestRoots 是已装包 manifest 的候选根目录（生产常量；单测可整体替换）。
// 实测（2026-12-14）：/vol1/@appcenter 50 目录仅 1 个带 manifest，/var/apps 59/62 带；
// 平台把 manifest 落在 /var/apps/<app>/，@appcenter/<app> 只放载荷（bin/ui）。
// installLocCache 为「安装位置」优先 @appcenter，用它读 manifest 会把归属证据读空。
var manifestRoots = func() []string {
	roots := []string{"/var/apps"}
	for v := 1; v <= 8; v++ {
		roots = append(roots, fmt.Sprintf("/vol%d/@appcenter", v))
	}
	return roots
}()

// installedFactsRefreshInterval 目录重建时刷新已装事实的最小间隔。
const installedFactsRefreshInterval = 10 * time.Minute

var (
	installedFactsRefreshMu sync.Mutex
	installedFactsRefreshAt time.Time
	noEvidenceLogged        sync.Map // app@version → time.Time（日志节流）
)

// manifestFacts 是从已装包 manifest 读到的事实。
type manifestFacts struct {
	Distributor string
	Maintainer  string
	Source      string
	Version     string
	Path        string
}

// parseManifestFacts 解析 fnpack manifest（key = value 行格式）。
func parseManifestFacts(b []byte, path string) manifestFacts {
	f := manifestFacts{Path: path}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val := strings.Trim(strings.TrimSpace(v), "`\"")
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "distributor":
			f.Distributor = val
		case "maintainer":
			f.Maintainer = val
		case "source":
			f.Source = val
		case "version":
			f.Version = val
		}
	}
	return f
}

// readManifestFacts 按候选根目录顺序找已装包的 manifest。
func readManifestFacts(appName string) (manifestFacts, bool) {
	appName = strings.TrimSpace(appName)
	if appName == "" {
		return manifestFacts{}, false
	}
	for _, root := range manifestRoots {
		p := filepath.Join(root, appName, "manifest")
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		f := parseManifestFacts(b, p)
		if f.Distributor != "" || f.Maintainer != "" {
			return f, true
		}
	}
	return manifestFacts{}, false
}

// installedFactsFor 先查持久化事实（FnDepot installed_app_meta 式），再回退现读。
// 持久化版本与平台已装版本不一致时不采信（换装后必须重新读取）。
func installedFactsFor(meta *attribution.InstalledMeta, appName, installedVersion string) (manifestFacts, bool) {
	if meta != nil {
		if f, ok := meta.Get(appName); ok {
			if installedVersion == "" || f.Version == "" || strictVersionEqual(f.Version, installedVersion) {
				return manifestFacts{Distributor: f.Distributor, Maintainer: f.Maintainer, Source: f.Source, Version: f.Version, Path: f.ManifestPath}, true
			}
		}
	}
	f, ok := readManifestFacts(appName)
	if ok && meta != nil {
		meta.Put(attribution.InstalledFact{
			AppName: appName, Distributor: f.Distributor, Maintainer: f.Maintainer,
			Source: f.Source, Version: f.Version, ManifestPath: f.Path,
		})
	}
	return f, ok
}

// refreshInstalledFacts 目录重建时补齐已装事实（10 分钟节流）。
func refreshInstalledFacts(meta *attribution.InstalledMeta, apps map[string]platform.InstalledApp) {
	if meta == nil || len(apps) == 0 {
		return
	}
	installedFactsRefreshMu.Lock()
	if time.Since(installedFactsRefreshAt) < installedFactsRefreshInterval {
		installedFactsRefreshMu.Unlock()
		return
	}
	installedFactsRefreshAt = time.Now()
	installedFactsRefreshMu.Unlock()
	for name, ia := range apps {
		if f, ok := meta.Get(name); ok && ia.Version != "" && f.Version != "" && strictVersionEqual(f.Version, ia.Version) {
			continue
		}
		if f, ok := readManifestFacts(name); ok {
			meta.Put(attribution.InstalledFact{
				AppName: name, Distributor: f.Distributor, Maintainer: f.Maintainer,
				Source: f.Source, Version: f.Version, ManifestPath: f.Path,
			})
		}
	}
}

// noteNoEvidence 记录「有手动安装但归属证据缺失」：保持现状但留下可观测痕迹，
// 不再静默回退（每 app@version 只打一次）。
func noteNoEvidence(appName, installedVersion string) {
	key := appName + "@" + installedVersion
	if _, loaded := noEvidenceLogged.LoadOrStore(key, time.Now()); loaded {
		return
	}
	log.Printf("[attribution] 已装包归属证据缺失（manualInstall，manifest 无作者信息）app=%s version=%s；保持官方/平台归属，不臆造来源", appName, installedVersion)
}
