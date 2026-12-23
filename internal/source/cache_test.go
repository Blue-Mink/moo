package source

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"moo/internal/config"
)

func cfgForCacheTest() *config.Config {
	return &config.Config{Sources: []config.SourceRef{{Name: "src", URL: "https://example.com"}}}
}

// TestSaveCacheConcurrent 回归：120 源并发刷新曾触发多个 SaveCache goroutine
// 交错写同一 tmp，产出「完整 JSON + 脏尾巴」的损坏快照。
func TestSaveCacheConcurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.json")

	for round := 0; round < 3; round++ {
		m := NewManager(cfgForCacheTest())
		m.cache["src"] = map[string]*App{
			"appx": {Name: "appx", Source: "src", Version: "1.0.0"},
		}
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := m.SaveCache(path); err != nil {
					t.Errorf("SaveCache: %v", err)
				}
			}()
		}
		wg.Wait()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if err := json.Unmarshal(raw, &cacheFile{}); err != nil {
			t.Fatalf("第 %d 轮并发写后快照不是合法 JSON: %v（size=%d）", round+1, err, len(raw))
		}
	}
}

// TestLoadCacheCorruptedTail 回归：损坏快照（合法文档 + 脏尾巴）仍应恢复。
func TestLoadCacheCorruptedTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.json")
	m := NewManager(cfgForCacheTest())
	m.cache["src"] = map[string]*App{"appx": {Name: "appx", Source: "src", Version: "1.0.0"}}
	if err := m.SaveCache(path); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	// 模拟并发交错损坏：文档后追加一段未闭合的 JSON 尾巴
	if err := os.WriteFile(path, append(raw, []byte(`,"changelog":"x","updated_at":""}`)[:]...), 0o644); err != nil {
		t.Fatal(err)
	}
	m2 := NewManager(cfgForCacheTest())
	n := m2.LoadCache(path)
	if n != 1 {
		t.Fatalf("损坏快照恢复源数 = %d, want 1", n)
	}
}

// waitForCacheSnapshot 轮询等待快照落盘且满足校验（落盘在后台 worker 中）。
func waitForCacheSnapshot(t *testing.T, path string, ok func(*cacheFile) bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var lastErr error
	for {
		raw, err := os.ReadFile(path)
		if err == nil {
			var cf cacheFile
			if uerr := json.Unmarshal(raw, &cf); uerr == nil && ok(&cf) {
				return
			} else if uerr != nil {
				lastErr = uerr
			} else {
				lastErr = fmt.Errorf("快照内容尚未达到期望：%s", string(raw))
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待落盘超时：%v", lastErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitManagerSaveIdle 等待 Manager 落盘 worker 完成当前批次并回到等待态
// （单测清理覆写包级 var 前必须调用，避免与 worker 抢读全局变量）。
func waitManagerSaveIdle(t *testing.T, m *Manager) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		m.saveStateMu.Lock()
		idle := !m.savePending && !m.saveFlushing
		m.saveStateMu.Unlock()
		if idle {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("等待落盘 worker 空闲超时")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// withTestSaveCacheGlobals 临时覆写防抖参数与 Marshal 钩子，返回调用计数函数。
func withTestSaveCacheGlobals(t *testing.T, debounce, maxDelay time.Duration) func() int {
	t.Helper()
	oldMarshal, oldDebounce, oldMaxDelay := saveCacheMarshal, saveCacheDebounce, saveCacheMaxDelay
	t.Cleanup(func() {
		saveCacheMarshal = oldMarshal
		saveCacheDebounce = oldDebounce
		saveCacheMaxDelay = oldMaxDelay
	})
	saveCacheDebounce = debounce
	saveCacheMaxDelay = maxDelay
	var mu sync.Mutex
	calls := 0
	saveCacheMarshal = func(v any) ([]byte, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return json.Marshal(v)
	}
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return calls
	}
}

// TestSaveCacheDebounceCoalesce 连续 50 次触发合并为一次落盘：
// 立即返回（不同步写盘），最终快照合法且 Marshal 只发生 1 次。
func TestSaveCacheDebounceCoalesce(t *testing.T) {
	marshalCalls := withTestSaveCacheGlobals(t, 40*time.Millisecond, 300*time.Millisecond)
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.json")
	m := NewManager(cfgForCacheTest())
	m.SetCachePath(path)
	for i := 0; i < 50; i++ {
		m.mu.Lock()
		m.cache["src"] = map[string]*App{
			"appx": {Name: "appx", Source: "src", Version: fmt.Sprintf("1.0.%d", i)},
		}
		m.mu.Unlock()
		m.saveIfConfigured()
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("saveIfConfigured 不应同步写盘（stat err=%v）", err)
	}
	waitForCacheSnapshot(t, path, func(cf *cacheFile) bool {
		sc, ok := cf.Sources["src"]
		return ok && len(sc.Apps) == 1 && sc.Apps["appx"] != nil && sc.Apps["appx"].Version == "1.0.49"
	})
	// 再等一个静默窗口，确认没有多余的第二轮落盘。
	waitManagerSaveIdle(t, m)
	time.Sleep(150 * time.Millisecond)
	if got := marshalCalls(); got != 1 {
		t.Fatalf("连续 50 次触发应只 Marshal 1 次，实际 %d", got)
	}
	waitManagerSaveIdle(t, m)
}

// TestSaveCacheDebounceSecondRound 第一次落盘后再次变更并触发，应能落盘第二版
// （worker 不会在首轮结束后永久停更）。
func TestSaveCacheDebounceSecondRound(t *testing.T) {
	marshalCalls := withTestSaveCacheGlobals(t, 30*time.Millisecond, 200*time.Millisecond)
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.json")
	m := NewManager(cfgForCacheTest())
	m.SetCachePath(path)
	setVersion := func(v string) {
		m.mu.Lock()
		m.cache["src"] = map[string]*App{"appx": {Name: "appx", Source: "src", Version: v}}
		m.mu.Unlock()
	}
	setVersion("1.0.0")
	m.saveIfConfigured()
	waitForCacheSnapshot(t, path, func(cf *cacheFile) bool {
		sc := cf.Sources["src"]
		return sc.Apps["appx"] != nil && sc.Apps["appx"].Version == "1.0.0"
	})
	setVersion("2.0.0")
	m.saveIfConfigured()
	waitForCacheSnapshot(t, path, func(cf *cacheFile) bool {
		sc := cf.Sources["src"]
		return sc.Apps["appx"] != nil && sc.Apps["appx"].Version == "2.0.0"
	})
	waitManagerSaveIdle(t, m)
	time.Sleep(120 * time.Millisecond)
	if got := marshalCalls(); got != 2 {
		t.Fatalf("两轮各触发一次，应共 Marshal 2 次，实际 %d", got)
	}
	waitManagerSaveIdle(t, m)
}

// TestSaveCacheDebounceMaxDelay 持续触发（始终未到静默窗口）时，最长等待
// 上限必须强制落盘一次。
func TestSaveCacheDebounceMaxDelay(t *testing.T) {
	withTestSaveCacheGlobals(t, 120*time.Millisecond, 150*time.Millisecond)
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.json")
	m := NewManager(cfgForCacheTest())
	m.SetCachePath(path)
	m.mu.Lock()
	m.cache["src"] = map[string]*App{"appx": {Name: "appx", Source: "src", Version: "1.0.0"}}
	m.mu.Unlock()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m.saveIfConfigured()
		if _, err := os.Stat(path); err == nil {
			// 停触发后等在途批次结算完，避免清理覆写包级 var 时 worker 仍在读。
			waitManagerSaveIdle(t, m)
			return
		}
		time.Sleep(25 * time.Millisecond) // 间隔 < 静默窗口，持续触发
	}
	t.Fatal("持续触发超过最长等待上限仍未落盘")
}

// TestFlushCacheImmediateAfterRename 改名后 FlushCache 必须同步落盘，
// 立即读文件就能看到新源名、且不含旧名（启动快照不再残留旧源）。
func TestFlushCacheImmediateAfterRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.json")
	m := NewManager(&config.Config{Sources: []config.SourceRef{{Name: "old", URL: "https://example.com"}}})
	m.SetCachePath(path)
	m.mu.Lock()
	m.cache["old"] = map[string]*App{"appx": {Name: "appx", Source: "old", Version: "1.0.0"}}
	m.mu.Unlock()

	if err := m.RenameSource("old", "new"); err != nil {
		t.Fatalf("RenameSource: %v", err)
	}
	m.FlushCache()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("FlushCache 返回后快照未落盘: %v", err)
	}
	var cf cacheFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		t.Fatalf("快照不是合法 JSON: %v", err)
	}
	if _, ok := cf.Sources["old"]; ok {
		t.Fatalf("改名后快照仍含旧源名 old: %s", raw)
	}
	sc, ok := cf.Sources["new"]
	if !ok || sc.Apps["appx"] == nil || sc.Apps["appx"].Source != "new" {
		t.Fatalf("改名后快照缺少 new/新 Source: %s", raw)
	}
}

// TestFlushCacheCancelsDebounce FlushCache 同步落盘后应清掉待落盘标记，
// 防抖 worker 不得再用旧快照补写一次覆盖或增加多余 Marshal。
func TestFlushCacheCancelsDebounce(t *testing.T) {
	marshalCalls := withTestSaveCacheGlobals(t, 150*time.Millisecond, 300*time.Millisecond)
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.json")
	m := NewManager(cfgForCacheTest())
	m.SetCachePath(path)
	setVersion := func(v string) {
		m.mu.Lock()
		m.cache["src"] = map[string]*App{"appx": {Name: "appx", Source: "src", Version: v}}
		m.mu.Unlock()
	}

	setVersion("1.0.0")
	m.saveIfConfigured()
	setVersion("2.0.0")
	m.FlushCache()
	waitForCacheSnapshot(t, path, func(cf *cacheFile) bool {
		sc := cf.Sources["src"]
		return sc.Apps["appx"] != nil && sc.Apps["appx"].Version == "2.0.0"
	})
	time.Sleep(220 * time.Millisecond)
	if got := marshalCalls(); got != 1 {
		t.Fatalf("FlushCache 后不应再额外 Marshal，实际 %d", got)
	}
	waitManagerSaveIdle(t, m)
}
