// Package attribution 记录「Moo 亲自从哪个源安装了哪个应用」的安装账本。
//
// 背景（2026-12-11 同名冲突卡）：/api/apps 的已装规范卡原先按 appname 分组后
// 「官方卡无条件优先」，不看平台安装来源与版本证据。当一个应用由 Moo 从社区源
// 手动安装、而官方目录恰好有同名应用时，安装态会被错误搬到官方卡（magpie 实锤）。
//
// 本包只解决「未来可判定」：安装/升级成功时记账（appname → 源 + 版本 + sha），
// 卸载/本地包安装/官方通道安装成功时清账。读取时**版本必须与平台报告的已装版本
// 严格相等**，否则视为失效——账本永远不能覆盖平台事实，只作补充证据。
//
// 账本放在 <dataDir>/cache/ 下（缓存语义）：损坏/丢失 = 降级为「无账本」，
// 绝不影响目录构建。文件 0600，tmp+rename 原子落盘。
package attribution

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"moo/internal/source"
)

const schemaVersion = 1

// Entry 一条安装记录（按 appname 唯一，后装覆盖先装）。
type Entry struct {
	AppName     string `json:"app_name"`
	Source      string `json:"source"`
	Version     string `json:"version"`
	Sha256      string `json:"sha256,omitempty"`
	InstalledAt string `json:"installed_at,omitempty"`
}

// Ledger 安装账本（并发安全；path 为空 = 不持久化的空账本）。
type Ledger struct {
	path string

	mu      sync.Mutex
	loaded  bool
	entries map[string]Entry
}

// New 创建账本；dataDir 为空时返回一个纯内存空账本（测试/降级用）。
func New(dataDir string) *Ledger {
	l := &Ledger{entries: map[string]Entry{}}
	if strings.TrimSpace(dataDir) != "" {
		l.path = filepath.Join(dataDir, "cache", "install_ledger.json")
	}
	return l
}

// SameVersion 版本严格相等：两侧都必须可解析（避免 CompareVersion 对不可比
// 版本返回 0 造成假相等，例如 "latest-2026.10.17" 与 "1.1.30"）。
func SameVersion(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	va, vb := source.ParseVersion(a), source.ParseVersion(b)
	return va.OK && vb.OK && source.CompareVersion(a, b) == 0
}

// Record 记录一次成功安装/升级。参数不全时静默忽略（证据不足，不记账）。
func (l *Ledger) Record(e Entry) {
	if l == nil {
		return
	}
	e.AppName = strings.TrimSpace(e.AppName)
	e.Source = strings.TrimSpace(e.Source)
	e.Version = strings.TrimSpace(e.Version)
	e.Sha256 = strings.TrimSpace(e.Sha256)
	if e.AppName == "" || e.Source == "" || e.Version == "" {
		return
	}
	e.InstalledAt = time.Now().UTC().Format(time.RFC3339)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	l.entries[e.AppName] = e
	l.saveLocked()
}

// Forget 删除某应用的账本记录（卸载/本地包安装/官方通道安装成功后调用）。
func (l *Ledger) Forget(appName string) {
	if l == nil {
		return
	}
	appName = strings.TrimSpace(appName)
	if appName == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	if _, ok := l.entries[appName]; !ok {
		return
	}
	delete(l.entries, appName)
	l.saveLocked()
}

// Lookup 查账本；仅当记录版本与平台报告的已装版本严格相等时命中。
func (l *Ledger) Lookup(appName, installedVersion string) (Entry, bool) {
	if l == nil {
		return Entry{}, false
	}
	appName = strings.TrimSpace(appName)
	if appName == "" || strings.TrimSpace(installedVersion) == "" {
		return Entry{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	e, ok := l.entries[appName]
	if !ok || !SameVersion(e.Version, installedVersion) {
		return Entry{}, false
	}
	return e, true
}
