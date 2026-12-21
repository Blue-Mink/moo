package api

// warm_backoff.go — 后台预热单项失败退避（issue #39，纯收益改造）。
//
// 背景：图标/README/预览图的后台预热一轮会遍历全部待补项；某个源持续失败
// （404/超时/坏图）时每轮都先打它一遍，白耗出站流量与时间预算。
// 这里按单项记失败退避：第 1 次失败 1 分钟后重试，连续失败 5 / 15 分钟封顶；
// 成功后立即清除；条目上限 4096 防映射无限膨胀。
// 只影响后台预热轮次（pending 过滤时跳过退避中的项）：用户按需请求路径
// （resolveIcon / proxyReadme / proxyPreview）绝不查询或修改该状态——
// 用户点开详情仍立即重试，体验不受影响。

import (
	"sync"
	"time"
)

const warmBackoffMaxEntries = 4096

var warmBackoffDelays = [...]time.Duration{
	1 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
}

type warmBackoffEntry struct {
	fails int
	until time.Time
	seen  time.Time
}

type warmBackoff struct {
	mu      sync.Mutex
	entries map[string]warmBackoffEntry
}

func newWarmBackoff() *warmBackoff {
	return &warmBackoff{entries: map[string]warmBackoffEntry{}}
}

var warmBackoffMap = newWarmBackoff()

// blocked 判断 key 是否仍在失败退避窗口内（now < until）。
func (b *warmBackoff) blocked(key string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[key]
	return ok && now.Before(e.until)
}

// fail 记一次失败：连续失败按 1min → 5min → 15min 封顶推进。
func (b *warmBackoff) fail(key string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.entries[key]
	e.fails++
	idx := e.fails - 1
	if idx >= len(warmBackoffDelays) {
		idx = len(warmBackoffDelays) - 1
	}
	e.until = now.Add(warmBackoffDelays[idx])
	e.seen = now
	if _, exists := b.entries[key]; !exists && len(b.entries) >= warmBackoffMaxEntries {
		b.evictLocked(now)
	}
	b.entries[key] = e
}

// evictLocked 先清过期条目，仍超上限则淘汰最久未更新的一条（调用方持锁）。
func (b *warmBackoff) evictLocked(now time.Time) {
	for k, e := range b.entries {
		if !now.Before(e.until) {
			delete(b.entries, k)
		}
	}
	if len(b.entries) < warmBackoffMaxEntries {
		return
	}
	oldestKey := ""
	var oldest time.Time
	for k, e := range b.entries {
		if oldestKey == "" || e.seen.Before(oldest) {
			oldestKey, oldest = k, e.seen
		}
	}
	if oldestKey != "" {
		delete(b.entries, oldestKey)
	}
}

// ok 成功即清除该项退避。
func (b *warmBackoff) ok(key string) {
	b.mu.Lock()
	delete(b.entries, key)
	b.mu.Unlock()
}

func (b *warmBackoff) reset() {
	b.mu.Lock()
	b.entries = map[string]warmBackoffEntry{}
	b.mu.Unlock()
}

func (b *warmBackoff) size() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.entries)
}

func warmBackoffBlocked(key string) bool {
	return warmBackoffMap.blocked(key, time.Now())
}

func warmBackoffFail(key string) {
	warmBackoffMap.fail(key, time.Now())
}

func warmBackoffOK(key string) {
	warmBackoffMap.ok(key)
}

// resetWarmBackoffForTest 仅测试用：清空全局退避表，避免用例互相影响。
func resetWarmBackoffForTest() {
	warmBackoffMap.reset()
}
