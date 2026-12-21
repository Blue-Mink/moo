package api

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// README 两级缓存——与图标同架构（2026-09 实测：gh-proxy 限流窗口内
// 30 个 README 19 个 502 死等 13s；上游健康时 3s 全过。限流是常态，
// 缓存是唯一可靠的解法）：
//
//	① 内存层 1h；② 磁盘层 7 天（<DataDir>/cache/readmes/，重启不丢）；
//	③ 负缓存 5min（仅原始 URL 明确 404 才记，纯超时不记）；
//	④ 后台预热（图标预热之后补 README 轮，3 并发）。
//
// stale-while-revalidate：竞速失败但磁盘层有旧内容时直接回退旧版，
// 详情页永远优先出内容而不是转圈 13s。
const (
	readmeMemTTL  = time.Hour
	readmeDiskTTL = 7 * 24 * time.Hour
	// 0.6.383：30min → 5min。0.6.382 已收紧「两条镜像 404 互票」判死口径，
	// 但残留误判仍要等半小时才自愈；缩短到 5min 让误判尽快自动重试。
	readmeNegTTL = 5 * time.Minute
	readmeMemMax = 512 // ~10KB × 512 ≈ 5MB
	// 0.6.326 终测（finding）：目录 2157 卡 > 2000 → 全量访问时 LRU 挤出已命中
	// 条目，叠加 raw 429 出现「200→502 反弹」（两轮扫描 24 例）。放宽到 4096，
	// 单条几 KB，磁盘增量约 20MB 量级。
	// issue #39：README 与 preview 共用同一磁盘层，原共用 4096 上限会互相挤掉
	// 导致重复下载；改为分类配额（按 key 前缀 preview| 区分）各自 LRU 淘汰。
	readmeDiskMax = 2048
	// previewDiskMax 预览图磁盘层配额（key 前缀 "preview|"）。详情页最多展示
	// 4 张，目录预览图总量远大于 README，单独给 4608 避免挤掉 README。
	previewDiskMax = 4608
	readmeWarmSem  = 3
	// 0.6.326 A1：未声明 README 的惰性自动探测预算（proxyReadmeAuto）。
	// 原 20s（阶段 1 10s）在 raw 挂起时让详情页卡满 20s；改 5s（阶段 1 3s）。
	readmeAutoBudget = 5 * time.Second
	readmeAutoStage1 = 3 * time.Second
	// 自动探测的瞬态失败（超时/429/5xx）短负缓存：30 秒内不再重付探测预算，
	// 又不像确定性 404 那样压 30min。0.6.326 残余 4（用户令「兜底容错」）：
	// 原 10min 会把偶发 raw 挂起当「没有 README」隐藏 10 分钟；降到 30s——
	// 单次挂起窗口内不重复付 5s 预算，窗口过后自动重探，README 区短隐即复现。
	readmeAutoNegTTL = 30 * time.Second
	// 0.6.326 残余 3（用户令「一并修复」）：**声明了 readme_url** 的卡原走
	// 25s 预算（serveReadmeURL）——上游 raw 挂起时理论最坏 ~24s。收紧到 8s：
	// 正常命中中位 0.35s（[race] 实测），8s 足够；挂起时由 stale-while-revalidate
	// 回退磁盘旧缓存，不再把详情页拖 20+ 秒。自动探测仍用更紧的 readmeAutoBudget(5s)。
	readmeDeclBudget = 8 * time.Second
	// 0.6.335 B2：内存层字节预算。0.6.334 实测内存层 57.7MB（512 条 × 均
	// 113KB；源码原假设「10KB×512≈5MB」，实际大 11 倍）。超大 README 只服务
	// 不入内存，总量超预算按最旧淘汰（目标堆 ≤80MB）。
	readmeMemMaxBytes = 12 << 20
	readmeMemEntryMax = 256 << 10
	// 0.6.580 软过期 + stale-while-revalidate：内容命中不再「1h/7d 内一律当新」，
	// age > readmeSoftTTL 就**非阻塞**触发一次后台重验：本次请求照旧秒出旧内容，
	// 前端凭响应头 X-Readme-Stale 在 ~2.5s 后自动补刷一次（AppDetailDialog）。
	// 失败退避 readmeRevalGap：上游挂掉时不会每次打开都重打一轮上游。
	// 内存零增长：每条约 48B 时间戳；single-flight + 并发上限 4，映射不随 URL 数增长。
	readmeSoftTTL     = time.Hour
	readmeRevalBudget = 20 * time.Second
	readmeRevalSem    = 4
	readmeRevalGap    = 5 * time.Minute
)

type readmeMemEntry struct {
	body    []byte
	ct      string
	expires time.Time
	// at 写入/确认时刻（0.6.580）：软过期判定用（time.Since(at) > readmeSoftTTL
	// 即触发后台重验）；与 expires 分开是因为 expires 只代表「还能不能命中」。
	at time.Time
	// tried 最近一次后台重验的发起时刻（0.6.580）：失败退避用——
	// 重验失败不推进 at，但 tried 前移，readmeRevalGap 内不再重打上游。
	tried time.Time
}

type readmeDiskRef struct {
	File string `json:"f"`
	CT   string `json:"ct"`
	TS   int64  `json:"ts"`
	// Tried 最近一次后台重验发起时刻（0.6.583）：>readmeMemEntryMax 的大 README
	// 只落磁盘不进内存，退避状态必须跟着索引走，否则失败退避对它失效（缺陷 2）。
	Tried int64 `json:"tr,omitempty"`
}

type readmeStore struct {
	dir string
	// 0.6.335 B2：字节预算（字段化便于单测收紧；默认见 const）
	memMaxBytes int64
	memEntryMax int

	mu sync.Mutex
	// gen 缓存代际（0.6.583）：Reset 时 ++；在途重验回来发现代际变了就丢弃结果，
	// 避免「刚清完缓存又被在途重验写回并续期」（缺陷 1）。
	gen      uint64
	mem      map[string]readmeMemEntry
	memBytes int64
	index    map[string]readmeDiskRef
	neg      map[string]time.Time

	loaded   bool
	savMu    sync.Mutex
	dirty    bool
	saveOnce sync.Once
	saveStop chan struct{}

	// 0.6.580 后台重验（stale-while-revalidate）：
	// revaling 只做 single-flight 去重（同 key 同时只跑一次），条数受
	// revalSem 并发上限约束（≤ readmeRevalSem），不随 URL 数增长。
	revalMu  sync.Mutex
	revaling map[string]chan struct{}
	revalSem chan struct{}
}

func newReadmeStore(dir string) *readmeStore {
	return &readmeStore{
		dir:         dir,
		memMaxBytes: readmeMemMaxBytes,
		memEntryMax: readmeMemEntryMax,
		mem:         map[string]readmeMemEntry{},
		index:       map[string]readmeDiskRef{},
		neg:         map[string]time.Time{},
		revaling:    map[string]chan struct{}{},
		revalSem:    make(chan struct{}, readmeRevalSem),
	}
}

// readmeStore 懒初始化（Server 字面量构造，不动构造点）。
func (s *Server) readmeStore() *readmeStore {
	s.readmeStoreOnce.Do(func() {
		dir := ""
		if s.cfg() != nil {
			dir = filepath.Join(dataDirOf(s), "cache", "readmes")
		}
		s.readmeStoreV = newReadmeStore(dir)
	})
	return s.readmeStoreV
}

// StopReadmeStore 优雅退出收尾落盘。
func (s *Server) StopReadmeStore() { s.readmeStore().stop() }

func (st *readmeStore) load() {
	if st.dir == "" || st.loaded {
		st.loaded = true
		return
	}
	st.loaded = true
	b, err := os.ReadFile(filepath.Join(st.dir, "index.json"))
	if err != nil {
		return
	}
	var idx map[string]readmeDiskRef
	if err := json.Unmarshal(b, &idx); err != nil {
		log.Printf("[readme-store] 索引损坏，重置: %v", err)
		return
	}
	now := time.Now()
	dropped := 0
	for k, r := range idx {
		if now.Sub(time.Unix(r.TS, 0)) > readmeDiskTTL {
			_ = os.Remove(filepath.Join(st.dir, r.File))
			dropped++
			continue
		}
		st.index[k] = r
	}
	log.Printf("[readme-store] 磁盘层加载: %d 个 README（%s，过期 %d）", len(st.index), st.dir, dropped)
	go func() {
		time.Sleep(5 * time.Second)
		st.reconcileDisk()
	}()
}

func (st *readmeStore) reconcileDisk() {
	if st.dir == "" {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	// ① 索引指向但文件缺失 → 丢索引（原 cleanupOrphans）。
	n := 0
	for k, r := range st.index {
		if _, err := os.Stat(filepath.Join(st.dir, r.File)); err != nil {
			delete(st.index, k)
			delete(st.mem, k) // 正文已不在磁盘，内存快照也不能再命中
			n++
		}
	}
	if n > 0 {
		st.dirty = true
		st.scheduleSave()
	}
	// ② 文件存在但索引里没有 → 永久不可达的孤儿正文，直接删。
	// 0.6.617：历史版本「按天部分清理 + Reset 整体清索引」会留下这类文件
	// （实测 1179 个 / 240MB+），只能靠这里兜底收敛。
	entries, err := os.ReadDir(st.dir)
	if err != nil {
		return
	}
	refs := make(map[string]struct{}, len(st.index))
	for _, r := range st.index {
		refs[r.File] = struct{}{}
	}
	orphans, freed := 0, int64(0)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		if _, ok := refs[name]; ok {
			continue
		}
		if fi, ierr := e.Info(); ierr == nil {
			freed += fi.Size()
		}
		if os.Remove(filepath.Join(st.dir, name)) == nil {
			orphans++
		}
	}
	if orphans > 0 {
		log.Printf("[readme-store] 清理孤儿正文: %d 个, 释放 %d B", orphans, freed)
	}
}

// Get 两级读：内存 → 磁盘（命中回灌内存）。签名保持不变——preview /
// readme-img 等多处共用本 store，软过期判定只走 GetMeta。
func (st *readmeStore) Get(key string) ([]byte, string, bool) {
	body, ct, ok, _ := st.GetMeta(key)
	return body, ct, ok
}

// GetMeta 同 Get，额外返回 stale（0.6.580）：内容 age > readmeSoftTTL 即
// 「软过期」——仍可直接出，但调用方应触发一次后台重验。
func (st *readmeStore) GetMeta(key string) (body []byte, ct string, ok bool, stale bool) {
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.getMetaLocked(key, now)
}

// getMetaLocked 同 GetMeta（调用方持锁；0.6.583 抽出——重验要在**同一把锁内**
// 完成「代际校验 + 读旧内容 + 写入」，才能与 Reset 原子互斥）。
func (st *readmeStore) getMetaLocked(key string, now time.Time) (body []byte, ct string, ok bool, stale bool) {
	if st.dir != "" {
		st.load()
	}
	if e, ok := st.mem[key]; ok && now.Before(e.expires) {
		return e.body, e.ct, true, now.Sub(e.at) > readmeSoftTTL
	}
	if r, ok := st.index[key]; ok {
		b, err := os.ReadFile(filepath.Join(st.dir, r.File))
		if err == nil && len(b) > 0 {
			// at 用磁盘 TS（内容真实抓取时刻），不是 now：重验失败后仍保持
			// 「软过期」判定，下一个请求会再试一次；若写 now 会白嫖一小时不再重验。
			at := time.Unix(r.TS, 0)
			st.memPutLocked(key, readmeMemEntry{body: b, ct: r.CT, expires: now.Add(readmeMemTTL), at: at})
			// 0.6.616（C2）：>readmeMemEntryMax 的条目按设计不进内存层，每次读都走
			// 本分支；此前硬编码 stale=false → 永远不触发后台重验，且下面 memPut
			// 续 expires 让它形式上永不过期 = 永久陈旧。与内存分支同口径按磁盘
			// TS 算软过期（其余行为不变：仍写回内存层、仍用磁盘 TS 作 at）。
			return b, r.CT, true, now.Sub(at) > readmeSoftTTL
		}
		_ = os.Remove(filepath.Join(st.dir, r.File))
		delete(st.index, key)
		st.dirty = true
		st.scheduleSave()
	}
	return nil, "", false, false
}

// Put 两级写（磁盘失败静默）。
func (st *readmeStore) Put(key string, body []byte, ct string) {
	if len(body) == 0 {
		return
	}
	if ct == "" {
		ct = "text/markdown; charset=utf-8"
	}
	now := time.Now()
	st.mu.Lock()
	st.putLocked(key, body, ct, now)
	st.mu.Unlock()
}

// putLocked 两级写的锁内实现（0.6.583 抽出，供 Put 与 applyReval 共用）。
func (st *readmeStore) putLocked(key string, body []byte, ct string, now time.Time) {
	st.memPutLocked(key, readmeMemEntry{body: body, ct: ct, expires: now.Add(readmeMemTTL), at: now})
	if st.dir != "" {
		st.load()
		sum := sha1.Sum([]byte(key))
		fname := hex.EncodeToString(sum[:8]) + ".md"
		st.index[key] = readmeDiskRef{File: fname, CT: ct, TS: now.Unix()}
		// 0.6.584（缺陷 ④）：正文在 Put 时就落盘。此前只在 Flush 写「内存里还在」的
		// 正文——>readmeMemEntryMax 的条目按设计不进内存，于是从未落盘（索引指向空气）；
		// 内存条目若在 Flush 前被淘汰也会同样丢正文。tmp+rename 保证原子可见。
		// 目录可能尚未创建（Flush 里才 MkdirAll）；先确保存在，否则首发必失败。
		_ = os.MkdirAll(st.dir, 0o755)
		if err := writeFileAtomic(filepath.Join(st.dir, fname), body); err != nil {
			log.Printf("[readme-store] 落盘失败 %s: %v", fname, err)
		}
		// issue #39：按类别独立配额做 LRU，只淘汰本类别最旧条目（不跨类）。
		isPreview := strings.HasPrefix(key, "preview|")
		limit := readmeDiskMax
		if isPreview {
			limit = previewDiskMax
		}
		st.evictDiskCategoryLocked(isPreview, limit)
		st.dirty = true
		st.scheduleSave()
	}
}

// evictDiskCategoryLocked 按类别做磁盘层 LRU 淘汰（调用方持锁）：
// preview 类别只看 "preview|" 前缀 key，其余归 README 类别；只删本类别
// 最旧（TS 最小）条目，直到不超过 limit。删除磁盘文件与索引保持同步。
func (st *readmeStore) evictDiskCategoryLocked(isPreview bool, limit int) {
	if limit <= 0 {
		return
	}
	for {
		count := 0
		oldestKey := ""
		var oldestTS int64
		for k, r := range st.index {
			if strings.HasPrefix(k, "preview|") != isPreview {
				continue
			}
			count++
			if oldestKey == "" || r.TS < oldestTS {
				oldestKey, oldestTS = k, r.TS
			}
		}
		if count <= limit || oldestKey == "" {
			return
		}
		_ = os.Remove(filepath.Join(st.dir, st.index[oldestKey].File))
		delete(st.index, oldestKey)
	}
}

// writeFileAtomic 先写临时文件再 rename，避免读到半截正文（0.6.584）。
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Touch 内容未变时只刷新「确认时刻」（0.6.580）：内存层 at + expires、
// 磁盘索引 TS 一起前移，避免同一条内容每小时重复全量下载。
func (st *readmeStore) Touch(key string) {
	st.mu.Lock()
	st.touchLocked(key, time.Now())
	st.mu.Unlock()
}

// touchLocked 只推进「确认时刻」的锁内实现（0.6.583 抽出）。
func (st *readmeStore) touchLocked(key string, now time.Time) {
	if e, ok := st.mem[key]; ok {
		e.at = now
		e.expires = now.Add(readmeMemTTL)
		st.mem[key] = e
	}
	if r, ok := st.index[key]; ok {
		r.TS = now.Unix()
		st.index[key] = r
	}
	if st.dir != "" {
		st.dirty = true
		st.scheduleSave()
	}
}

// Reset 清空两级缓存的内存视图（0.6.580）：清缓存（清空 cache 目录）后
// 内存层与磁盘索引都必须失效，否则「清了还是旧内容」。
// 注：磁盘文件本身由 cleanAppCacheWithDays 删除；这里只丢弃内存条目与索引。
func (st *readmeStore) Reset() {
	st.mu.Lock()
	// 0.6.583：代际前进 → 所有「清缓存之前发起」的在途重验结果一律丢弃（缺陷 1）。
	st.gen++
	st.mem = map[string]readmeMemEntry{}
	st.memBytes = 0
	st.index = map[string]readmeDiskRef{}
	st.neg = map[string]time.Time{}
	if st.dir != "" {
		st.dirty = true
		st.scheduleSave()
	}
	st.mu.Unlock()
}

// PurgeFiles 从索引/内存中精确移除指定磁盘文件（0.6.617）。
// 缓存清理只删了部分文件时必须走这里：Reset 会把整个索引清空，而未被
// 删除的新文件从此没有索引引用，变成永远不可达的孤儿正文。
func (st *readmeStore) PurgeFiles(files map[string]bool) {
	if len(files) == 0 {
		return
	}
	st.mu.Lock()
	if st.dir != "" {
		st.load()
	}
	st.gen++ // 在途重验结果一律丢弃（与 Reset 同口径）
	st.mem = map[string]readmeMemEntry{}
	st.memBytes = 0
	for k, r := range st.index {
		if files[r.File] {
			delete(st.index, k)
		}
	}
	if st.dir != "" {
		st.dirty = true
		st.scheduleSave()
	}
	st.mu.Unlock()
}

// Stats 缓存占用快照（0.6.580，供 /api/about/mem 验收「内存不涨」）。
func (st *readmeStore) Stats() map[string]any {
	st.mu.Lock()
	memEntries := len(st.mem)
	memBytes := st.memBytes
	diskEntries := len(st.index)
	negEntries := len(st.neg)
	st.mu.Unlock()
	st.revalMu.Lock()
	revaling := len(st.revaling)
	st.revalMu.Unlock()
	return map[string]any{
		"mem_entries":  memEntries,
		"mem_bytes":    memBytes,
		"disk_entries": diskEntries,
		"neg_entries":  negEntries,
		"revalidating": revaling,
	}
}

// Revalidate 软过期内容的后台重验（stale-while-revalidate，0.6.580）。
//
// 语义（全部非阻塞——调用方立即返回，绝不把 README 请求拖慢）：
//   - 同一 key 同时只跑一次（single-flight），后到者直接复用进行中的那轮；
//   - 全局并发上限 readmeRevalSem，抢不到额度就本次放弃（不排队，下次命中再试）；
//   - 失败退避 readmeRevalGap：失败后 5 分钟内不再为同一 key 重打上游
//     （否则上游挂掉时每次打开详情页都会白打一轮）；
//   - fetch 成功且与当前内容 bytes.Equal → 只 Touch（推进确认时刻）；
//     内容真的变了才 Put；失败不推进任何时刻，退避窗过后可重试。
//
// 返回 true = 本次确实发起了重验，或该 key 已有一轮在跑——调用方据此给响应
// 加 X-Readme-Stale 头，前端在 ~2.5s 后自动补刷一次（拿到新内容）。
func (st *readmeStore) Revalidate(key string, fetch func(context.Context) ([]byte, string, bool)) bool {
	now := time.Now()
	st.revalMu.Lock()
	_, running := st.revaling[key]
	st.revalMu.Unlock()
	if running {
		return true
	}
	// 退避窗内不重复打上游（tried 只在发起重验时前移，失败也保留）。
	// 0.6.583：退避状态同时看内存与磁盘索引——>readmeMemEntryMax 的大 README
	// 不进内存层，只看 mem 会让退避失效（缺陷 2）。
	st.mu.Lock()
	if t := st.lastTriedLocked(key); !t.IsZero() && now.Sub(t) < readmeRevalGap {
		st.mu.Unlock()
		return false
	}
	gen := st.gen // 0.6.583：代际快照，回来时据此丢弃「清缓存前发起」的结果
	st.mu.Unlock()

	select {
	case st.revalSem <- struct{}{}:
	default:
		return false // 并发额度满：不排队，保证请求零等待
	}

	st.revalMu.Lock()
	if _, dup := st.revaling[key]; dup {
		// 竞态：另一路刚发起，复用它的那轮。
		st.revalMu.Unlock()
		<-st.revalSem
		return true
	}
	ch := make(chan struct{})
	st.revaling[key] = ch
	st.revalMu.Unlock()

	st.mu.Lock()
	st.markTriedLocked(key, now)
	st.mu.Unlock()

	go func() {
		defer func() { <-st.revalSem }()
		defer st.finishReval(key, ch)
		// 不继承请求 ctx：用户断开不该打断重验（后台有独立预算）。
		ctx, cancel := context.WithTimeout(context.Background(), readmeRevalBudget)
		defer cancel()
		body, ct, ok := fetch(ctx)
		if !ok || len(body) == 0 {
			return
		}
		// 0.6.583：代际校验 + 读旧内容 + 写入在同一把锁内完成（见 applyReval）。
		st.applyReval(key, body, ct, gen)
	}()
	return true
}

// finishReval 摘掉 single-flight 占位并唤醒等待者。
func (st *readmeStore) finishReval(key string, ch chan struct{}) {
	st.revalMu.Lock()
	delete(st.revaling, key)
	st.revalMu.Unlock()
	close(ch)
}

// lastTriedLocked 最近一次重验发起时刻（mem 与磁盘索引取较新；调用方持锁）。
func (st *readmeStore) lastTriedLocked(key string) time.Time {
	var t time.Time
	if e, ok := st.mem[key]; ok {
		t = e.tried
	}
	if r, ok := st.index[key]; ok && r.Tried > 0 {
		if rt := time.Unix(r.Tried, 0); rt.After(t) {
			t = rt
		}
	}
	return t
}

// markTriedLocked 记录重验发起时刻（失败也保留，用于 readmeRevalGap 退避）。
func (st *readmeStore) markTriedLocked(key string, now time.Time) {
	if e, ok := st.mem[key]; ok {
		e.tried = now
		st.mem[key] = e
	}
	if r, ok := st.index[key]; ok {
		r.Tried = now.Unix()
		st.index[key] = r
		if st.dir != "" {
			st.dirty = true
			st.scheduleSave()
		}
	}
}

// applyReval 应用后台重验结果（0.6.583）：代际不一致（期间 Reset 过）直接丢弃；
// 内容相同只推进确认时刻，不同才整条替换。整段持锁，与 Reset 原子互斥。
func (st *readmeStore) applyReval(key string, body []byte, ct string, gen uint64) bool {
	if len(body) == 0 {
		return false
	}
	if ct == "" {
		ct = "text/markdown; charset=utf-8"
	}
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	if gen != st.gen {
		return false
	}
	if cur, _, has, _ := st.getMetaLocked(key, now); has && bytes.Equal(cur, body) {
		st.touchLocked(key, now)
		return true
	}
	st.putLocked(key, body, ct, now)
	return true
}

// memPutLocked 写 README 内存层（调用方持锁；0.6.335 B2）。
// 单条 > memEntryMax 只落磁盘（超大 README 每次从磁盘读，page cache 兜底）；
// 写入后按条数 + 字节双预算淘汰。
func (st *readmeStore) memPutLocked(key string, e readmeMemEntry) {
	if e.at.IsZero() {
		// 兜底：不传 at 的写入视为「刚拿到的内容」，否则零值会被判成软过期，
		// 每次命中都触发重验（重验风暴）。
		e.at = time.Now()
	}
	if old, ok := st.mem[key]; ok {
		st.memBytes -= int64(len(old.body))
		delete(st.mem, key)
	}
	if st.memEntryMax > 0 && len(e.body) > st.memEntryMax {
		return
	}
	st.mem[key] = e
	st.memBytes += int64(len(e.body))
	if len(st.mem) > readmeMemMax || (st.memMaxBytes > 0 && st.memBytes > st.memMaxBytes) {
		st.evictMemLocked()
	}
}

// evictMemLocked 到顶两段淘汰：先清过期，仍超保留最近一半（调用方持锁）；
// 0.6.335 B2 追加字节预算，条数未超但字节超预算时继续从最旧丢。
func (st *readmeStore) evictMemLocked() {
	now := time.Now()
	type kv struct {
		k string
		e readmeMemEntry
	}
	live := make([]kv, 0, len(st.mem))
	for k, e := range st.mem {
		if now.Before(e.expires) {
			live = append(live, kv{k, e})
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].e.expires.After(live[j].e.expires) })
	keep := readmeMemMax / 2
	if keep > len(live) {
		keep = len(live)
	}
	kept := make(map[string]readmeMemEntry, keep)
	var keptBytes int64
	for i := 0; i < keep; i++ {
		size := int64(len(live[i].e.body))
		if st.memMaxBytes > 0 && keptBytes+size > st.memMaxBytes && len(kept) > 0 {
			break
		}
		kept[live[i].k] = live[i].e
		keptBytes += size
	}
	st.mem = kept
	st.memBytes = keptBytes
}

func (st *readmeStore) scheduleSave() {
	if st.dir == "" {
		return
	}
	st.saveOnce.Do(func() {
		st.saveStop = make(chan struct{})
		go func() {
			t := time.NewTicker(2 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-st.saveStop:
					return
				case <-t.C:
					st.Flush()
				}
			}
		}()
	})
}

// Flush 同步落盘（脏时）。
func (st *readmeStore) Flush() {
	st.mu.Lock()
	d := st.dirty
	st.dirty = false
	st.mu.Unlock()
	if !d || st.dir == "" {
		return
	}
	st.savMu.Lock()
	defer st.savMu.Unlock()
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return
	}
	st.mu.Lock()
	idx := make(map[string]readmeDiskRef, len(st.index))
	for k, r := range st.index {
		idx[k] = r
	}
	memSnap := make(map[string][]byte, len(st.mem))
	for k, e := range st.mem {
		if len(e.body) > 0 && time.Now().Before(e.expires) {
			memSnap[k] = e.body
		}
	}
	st.mu.Unlock()
	b, err := json.Marshal(idx)
	if err != nil {
		return
	}
	for k, r := range idx {
		if data, ok := memSnap[k]; ok {
			if err := os.WriteFile(filepath.Join(st.dir, r.File), data, 0o644); err != nil {
				log.Printf("[readme-store] 落盘失败 %s: %v", r.File, err)
			}
		}
	}
	tmp := filepath.Join(st.dir, "index.json."+time.Now().Format("20060102150405.000000000"))
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, filepath.Join(st.dir, "index.json"))
}

// stop 收尾：落盘 + 停 saver。
func (st *readmeStore) stop() {
	st.Flush()
	if st.saveStop != nil {
		close(st.saveStop)
		st.saveStop = nil
	}
}

// MarkNegative 明确 404 记 30min（纯超时不记）。
func (st *readmeStore) MarkNegative(key string) {
	st.markNegativeTTL(key, readmeNegTTL)
}

// markNegativeTTL 自定义时长的负缓存（0.6.326 A1）：自动探测的瞬态失败
// （raw 挂起/429/5xx）用短 TTL——10 分钟内不再重新付一遍探测预算，但也不会
// 像确定性 404 那样压 30min，避免把限流窗口当成「应用没有 README」。
func (st *readmeStore) markNegativeTTL(key string, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	st.mu.Lock()
	if len(st.neg) > 512 {
		st.neg = map[string]time.Time{}
	}
	st.neg[key] = time.Now().Add(ttl)
	st.mu.Unlock()
}

func (st *readmeStore) IsNegative(key string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	t, ok := st.neg[key]
	return ok && time.Now().Before(t)
}

// Has 预热跳过判断。
func (st *readmeStore) Has(key string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if e, ok := st.mem[key]; ok && time.Now().Before(e.expires) {
		return true
	}
	if st.dir != "" {
		st.load()
		_, ok := st.index[key]
		return ok
	}
	return false
}

// Preflight 提前加载磁盘索引（避免首请求承担扫描）。
func (st *readmeStore) Preflight() {
	st.mu.Lock()
	st.load()
	st.mu.Unlock()
}

// warmReadmesPass README 预热一轮（图标预热之后跑，3 并发、预算内）。
// 0.6.312 B3/F9：范围 = 当前去重档位可见集（此前全目录）。
// issue #39 纯收益版：不截断条目/字节；失败项记 warm 退避，成功即清除；
// 结束日志带本轮成功响应总字节（bytes=）。
func (s *Server) warmReadmesPass(ctx context.Context, budget time.Duration) {
	st := s.readmeStore()
	var pending []*appRef
	for _, a := range s.visibleSourceApps() {
		if a.ReadmeURL == "" {
			continue
		}
		key := "readme2|" + a.ReadmeURL // 与 proxyReadme 同版本段（MED-1 残留失效）
		if st.Has(key) || st.IsNegative(key) || warmBackoffBlocked(key) {
			continue
		}
		pending = append(pending, &appRef{a: a, key: key})
	}
	if len(pending) == 0 {
		return
	}
	log.Printf("[readme-warm] %d 个 README 待预热（预算 %s）", len(pending), budget)
	pctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	sem := make(chan struct{}, readmeWarmSem)
	var wg sync.WaitGroup
	hit := 0
	bytesHit := int64(0)
	var hitMu sync.Mutex
	for _, ref := range pending {
		if pctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(ref *appRef) {
			defer wg.Done()
			defer func() { <-sem }()
			body, mime, dead, winner, err := s.fetchReadmeRace(pctx, ref.a.ReadmeURL, true)
			if err == nil && len(body) > 0 {
				n := int64(len(body))
				warmBackoffOK(ref.key)
				// 0.6.326（审计 MED-1）：与 proxyReadme 同口径——按实际命中的
				// 文件 URL 绝对化相对图片，避免仓库页回落取到的 README 破图。
				if winner != "" {
					body = rewriteRelImages(body, readmeWinnerBase(winner))
				}
				st.Put(ref.key, body, mime)
				hitMu.Lock()
				hit++
				bytesHit += n
				hitMu.Unlock()
				return
			}
			warmBackoffFail(ref.key)
			if dead {
				st.MarkNegative(ref.key)
			}
		}(ref)
	}
	wg.Wait()
	log.Printf("[readme-warm] 预热完成: %d/%d 命中, bytes=%d", hit, len(pending), bytesHit)
}

// warmPreviewsPass 0.6.331 P1：预览图预热一轮（4 并发、预算内）。
//
// 背景：预览图首次抓取要跑完整候选竞速（深度测试实测 0.58s 已热 / 7.4s 轻载，
// 源同步风暴下更慢）。详情页轮播最多 4 张，用户点开就等图。预热把「有预览图的
// 可见应用」提前灌进两级缓存，用户打开详情即命中（毫秒级），与图标/README
// 预热同一节奏、同一活性门控（UI 长时间不访问时整轮跳过）。
//
// 只预热前 4 张（页面最多展示 4 张），单应用去重、已缓存/已负缓存跳过。
func (s *Server) warmPreviewsPass(ctx context.Context, budget time.Duration) {
	st := s.readmeStore()
	type pvRef struct{ url, key string }
	var pending []pvRef
	seen := make(map[string]bool, 256)
	for _, a := range s.visibleSourceApps() {
		for i, u := range a.PreviewURLs {
			if i >= 4 {
				break
			}
			if u == "" {
				continue
			}
			key := "preview|" + u
			if seen[key] || st.Has(key) || st.IsNegative(key) || warmBackoffBlocked(key) {
				continue
			}
			seen[key] = true
			pending = append(pending, pvRef{url: u, key: key})
		}
	}
	if len(pending) == 0 {
		return
	}
	log.Printf("[preview-warm] %d 张预览图待预热（预算 %s）", len(pending), budget)
	pctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	sem := make(chan struct{}, previewWarmSem)
	var wg sync.WaitGroup
	hit := 0
	bytesHit := int64(0)
	var hitMu sync.Mutex
	for _, ref := range pending {
		if pctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(ref pvRef) {
			defer wg.Done()
			defer func() { <-sem }()
			body, mime, dead, err := s.fetchPreviewShared(pctx, ref.url)
			if err == nil && len(body) > 0 {
				warmBackoffOK(ref.key)
				st.Put(ref.key, body, mime)
				hitMu.Lock()
				hit++
				bytesHit += int64(len(body))
				hitMu.Unlock()
				return
			}
			warmBackoffFail(ref.key)
			// 确定性失败（404 / 非图片）记负缓存，与 proxyPreview 同口径；
			// 瞬态失败不记，下一轮预热自然重试。
			if dead || errors.Is(err, errPreviewNotImage) {
				st.MarkNegative(ref.key)
			}
		}(ref)
	}
	wg.Wait()
	log.Printf("[preview-warm] 预热完成: %d/%d 命中, bytes=%d", hit, len(pending), bytesHit)
}
