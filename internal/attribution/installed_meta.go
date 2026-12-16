package attribution

// InstalledMeta 持久化「已装包 manifest 的作者信息」（2026-12-14，对齐 FnDepot 的 installed_app_meta）。
//
// 归属裁决要回答「这个已装包是谁发的」。每次重建目录都现读安装目录，一旦路径不对
// （实锤：平台把 manifest 落在 /var/apps/<app>/，/volN/@appcenter/<app>/ 只有载荷），
// 证据就为空，于是静默回退官方卡。本缓存把读到的 distributor/maintainer/version 落盘，
// 下次优先采信；版本与平台报的已装版本不一致时不采信（换装后必须重新读取）。

import (
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// InstalledFact 一条已装包事实（按 appname 唯一，后装覆盖先装）。
type InstalledFact struct {
	AppName      string `json:"app_name"`
	Distributor  string `json:"distributor,omitempty"`
	Maintainer   string `json:"maintainer,omitempty"`
	Source       string `json:"source,omitempty"`
	Version      string `json:"version,omitempty"`
	ManifestPath string `json:"manifest_path,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

// InstalledMeta 已装包事实缓存（并发安全；path 为空 = 纯内存，测试/降级用）。
type InstalledMeta struct {
	path    string
	mu      sync.Mutex
	loaded  bool
	entries map[string]InstalledFact
}

// NewInstalledMeta 创建缓存；dataDir 为空时返回纯内存实例。
func NewInstalledMeta(dataDir string) *InstalledMeta {
	m := &InstalledMeta{entries: map[string]InstalledFact{}}
	if strings.TrimSpace(dataDir) != "" {
		m.path = filepath.Join(dataDir, "cache", "installed_meta.json")
	}
	return m
}

// Put 记录一条事实；appname 或作者信息全空时静默忽略（证据不足）。
func (m *InstalledMeta) Put(f InstalledFact) {
	if m == nil {
		return
	}
	f.AppName = strings.TrimSpace(f.AppName)
	f.Distributor = strings.TrimSpace(f.Distributor)
	f.Maintainer = strings.TrimSpace(f.Maintainer)
	f.Source = strings.TrimSpace(f.Source)
	f.Version = strings.TrimSpace(f.Version)
	if f.AppName == "" || (f.Distributor == "" && f.Maintainer == "") {
		return
	}
	f.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked()
	m.entries[f.AppName] = f
	m.saveLocked()
}

// Get 按 appname 查事实（不考虑版本；版本策略由调用方裁决）。
func (m *InstalledMeta) Get(appName string) (InstalledFact, bool) {
	if m == nil {
		return InstalledFact{}, false
	}
	appName = strings.TrimSpace(appName)
	if appName == "" {
		return InstalledFact{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked()
	f, ok := m.entries[appName]
	return f, ok
}

// Forget 删除一条事实（本地包换装/卸载后调用）。
func (m *InstalledMeta) Forget(appName string) {
	if m == nil {
		return
	}
	appName = strings.TrimSpace(appName)
	if appName == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked()
	if _, ok := m.entries[appName]; !ok {
		return
	}
	delete(m.entries, appName)
	m.saveLocked()
}

// Len 当前事实条数（诊断用）。
func (m *InstalledMeta) Len() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked()
	return len(m.entries)
}
