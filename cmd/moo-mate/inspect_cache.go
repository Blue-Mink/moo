package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
)

// syncDownloadBudgetBytes 0.2.79：整轮全量同步的下载总字节预算（1 GiB）。
// 超预算的候选直接跳过、等下轮再检查，避免异常情况再次出现 12GB/轮的流量风暴。
const syncDownloadBudgetBytes int64 = 1 << 30

var errInspectBudget = errors.New("本轮下载总字节预算已用尽，稍后自动重试")

// inspectCache 0.2.79：同一轮同步内的 FPK 解析缓存。
// 同一 URL 或同一 sha256 只下载一次；失败也缓存，避免同轮同包反复打镜像。
type inspectCache struct {
	mu     sync.Mutex
	byURL  map[string]*fpkMeta
	bySHA  map[string]*fpkMeta
	errs   map[string]error
	budget int64
	used   int64
}

func newInspectCache() *inspectCache {
	return &inspectCache{
		byURL:  make(map[string]*fpkMeta),
		bySHA:  make(map[string]*fpkMeta),
		errs:   make(map[string]error),
		budget: syncDownloadBudgetBytes,
	}
}

func (k *inspectCache) get(d discoveredApp) (*fpkMeta, bool) {
	if k == nil {
		return nil, false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if m, ok := k.byURL[d.DownloadURL]; ok {
		return m, true
	}
	if d.Sha256 != "" {
		if m, ok := k.bySHA[strings.ToLower(d.Sha256)]; ok {
			return m, true
		}
	}
	return nil, false
}

func (k *inspectCache) getErr(u string) (error, bool) {
	if k == nil {
		return nil, false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	err, ok := k.errs[u]
	return err, ok
}

func (k *inspectCache) put(d discoveredApp, meta *fpkMeta, err error) {
	if k == nil {
		return
	}
	if errors.Is(err, errInspectBudget) {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err != nil {
		k.errs[d.DownloadURL] = err
		return
	}
	k.byURL[d.DownloadURL] = meta
	if d.Sha256 != "" {
		k.bySHA[strings.ToLower(d.Sha256)] = meta
	}
	if meta != nil && meta.Sha256 != "" {
		k.bySHA[strings.ToLower(meta.Sha256)] = meta
	}
}

// allow 预估本次下载是否会超过整轮预算；size=0 表示未知，仍有余额就放行，下载后按实际 size 记账。
func (k *inspectCache) allow(size int64) bool {
	if k == nil || k.budget <= 0 {
		return true
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if size > 0 {
		return k.used+size <= k.budget
	}
	return k.used < k.budget
}

func (k *inspectCache) charge(n int64) {
	if k == nil || n <= 0 {
		return
	}
	k.mu.Lock()
	k.used += n
	k.mu.Unlock()
}

// remainingLimit 返回本轮还能下载的字节上限；budget<=0 表示不设预算（仍受 1GiB 单包上限）。
func (k *inspectCache) remainingLimit() (int64, bool) {
	if k == nil {
		return 1 << 30, false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.budget <= 0 {
		return 1 << 30, false
	}
	r := k.budget - k.used
	if r < 0 {
		r = 0
	}
	return r, true
}

type countingReader struct {
	r io.Reader
	n int64
}

func (cr *countingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	cr.n += int64(n)
	return n, err
}

// downloadAndInspectCached 走缓存下载/解析；nil 缓存等同直接下载。
func (c *companion) downloadAndInspectCached(ctx context.Context, d discoveredApp, cache *inspectCache) (*fpkMeta, error) {
	limit := int64(1 << 30)
	if cache != nil {
		if meta, ok := cache.get(d); ok {
			return meta, nil
		}
		if err, ok := cache.getErr(d.DownloadURL); ok {
			return nil, err
		}
		if !cache.allow(d.Size) {
			return nil, errInspectBudget
		}
		var hasBudget bool
		limit, hasBudget = cache.remainingLimit()
		if hasBudget && limit <= 0 {
			return nil, errInspectBudget
		}
	}
	meta, read, err := c.downloadAndInspectLimit(ctx, d.DownloadURL, limit)
	if cache != nil {
		// 失败/损坏的下载也按实际读取字节记账，避免坏镜像用畸形包绕过 1GiB 预算。
		cache.charge(read)
	}
	cache.put(d, meta, err)
	return meta, err
}
