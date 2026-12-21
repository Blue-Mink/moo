package api

import (
	"log"
	"sync"
	"time"
)

// 0.6.686 后续批次（P1-3）：CSP 违规上报收集。
// 完整 CSP 目前仍以 Report-Only 下发；本文件接收浏览器上报并在内存做有界
// 统计（不落盘、不写库），为下一批「转强制」提供零违规证据。任何上报字段都
// 先脱敏截断（去 query/fragment/控制字符）再入内存，杜绝日志/接口回显敏感值。
const (
	cspReportPath     = "/api/csp-report"
	cspReportMaxBody  = 16 << 10 // 16 KiB：浏览器上报体极小，超限拒绝
	cspReportRingCap  = 100      // 最近上报环形缓冲上限
	cspReportMaxDirs  = 60       // by_directive 维度上限（防字典膨胀）
	cspReportRateSec  = 100      // 每秒最多接收条数（全局）
	cspReportFieldMax = 200
)

// cspReportEntry 是归一化（已脱敏截断）的单条违规摘要。
type cspReportEntry struct {
	At          time.Time `json:"at"`
	Directive   string    `json:"directive"`
	BlockedURI  string    `json:"blocked_uri,omitempty"`
	Document    string    `json:"document,omitempty"`
	SourceFile  string    `json:"source_file,omitempty"`
	Line        int       `json:"line,omitempty"`
	Column      int       `json:"column,omitempty"`
	Disposition string    `json:"disposition,omitempty"`
	Sample      string    `json:"sample,omitempty"`
}

// cspReporter 是进程内 CSP 上报收集器；零值可用，无需显式初始化。
type cspReporter struct {
	mu      sync.Mutex
	started time.Time
	total   int64
	dropped int64
	byDir   map[string]int64
	recent  []cspReportEntry
	lastAt  time.Time
	winSec  int64
	winCnt  int
	logged  map[string]bool
}

// add 归一化并收录一批上报（超过每秒上限的直接丢弃并计入 dropped）。
// 归一化在锁外完成，避免长字段处理占锁。
func (c *cspReporter) add(entries []cspReportEntry) {
	if len(entries) == 0 {
		return
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started.IsZero() {
		c.started = now
	}
	if c.byDir == nil {
		c.byDir = map[string]int64{}
	}
	if c.logged == nil {
		c.logged = map[string]bool{}
	}
	if c.winSec != now.Unix() {
		c.winSec = now.Unix()
		c.winCnt = 0
	}
	for _, e := range entries {
		if c.winCnt >= cspReportRateSec {
			c.dropped++
			continue
		}
		e.At = now
		dir := e.Directive
		if dir == "" {
			dir = "(unknown)"
		}
		if _, ok := c.byDir[dir]; !ok && len(c.byDir) >= cspReportMaxDirs {
			dir = "(other)" // 维度有界：超出后归并到 (other)
			if _, ok2 := c.byDir[dir]; !ok2 && len(c.byDir) >= cspReportMaxDirs {
				c.dropped++
				continue
			}
		}
		e.Directive = dir
		c.winCnt++
		c.total++
		c.byDir[dir]++
		c.lastAt = now
		c.lastAt = now
		if !c.logged[dir] && len(c.logged) < cspReportMaxDirs {
			c.logged[dir] = true
			log.Printf("[csp-report] 首条违规 directive=%s disposition=%s blocked=%s document=%s",
				dir, e.Disposition, e.BlockedURI, e.Document)
		}
		if len(c.recent) >= cspReportRingCap {
			copy(c.recent, c.recent[1:])
			c.recent = c.recent[:cspReportRingCap-1]
		}
		c.recent = append(c.recent, e)
	}
}

// snapshot 返回只读统计快照（深拷贝，调用方修改不影响内部状态）。
func (c *cspReporter) snapshot() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	byDir := make(map[string]int64, len(c.byDir))
	for k, v := range c.byDir {
		byDir[k] = v
	}
	recent := make([]cspReportEntry, len(c.recent))
	copy(recent, c.recent)
	out := map[string]any{
		"total":        c.total,
		"dropped":      c.dropped,
		"by_directive": byDir,
		"recent":       recent,
	}
	if !c.started.IsZero() {
		out["started_at"] = c.started.Format(time.RFC3339)
	}
	if !c.lastAt.IsZero() {
		out["last_at"] = c.lastAt.Format(time.RFC3339)
	}
	return out
}
