package api

// issue39_purewin_test.go — 纯收益改造新增护栏：
// ① 后台预热单项失败退避（1→5→15min、上限、成功清除、并发安全）；
// ② readmeStore 磁盘层按类别配额（readme 2048 / preview 4608），互不挤出。

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestWarmBackoffSchedule(t *testing.T) {
	b := newWarmBackoff()
	t0 := time.Now()
	if b.blocked("k", t0) {
		t.Fatal("新 key 不应在退避中")
	}
	b.fail("k", t0) // 1min
	if !b.blocked("k", t0.Add(59*time.Second)) {
		t.Fatal("第 1 次失败后 59s 应仍被阻塞")
	}
	if b.blocked("k", t0.Add(61*time.Second)) {
		t.Fatal("第 1 次失败退避只应 1min")
	}
	t1 := t0.Add(2 * time.Minute)
	b.fail("k", t1) // 5min
	if !b.blocked("k", t1.Add(4*time.Minute)) || b.blocked("k", t1.Add(6*time.Minute)) {
		t.Fatal("第 2 次失败退避应为 5min")
	}
	t2 := t1.Add(10 * time.Minute)
	b.fail("k", t2) // 15min 封顶
	if !b.blocked("k", t2.Add(14*time.Minute)) || b.blocked("k", t2.Add(16*time.Minute)) {
		t.Fatal("第 3 次失败退避应为 15min 封顶")
	}
	b.fail("k2", t2)
	b.ok("k2")
	if b.blocked("k2", t2) {
		t.Fatal("ok() 成功后应立即清除退避")
	}
}

func TestWarmBackoffCap(t *testing.T) {
	b := newWarmBackoff()
	now := time.Now()
	for i := 0; i < warmBackoffMaxEntries+50; i++ {
		b.fail(fmt.Sprintf("k-%d", i), now)
	}
	if got := b.size(); got > warmBackoffMaxEntries {
		t.Fatalf("退避表超过上限：%d > %d", got, warmBackoffMaxEntries)
	}
}

func TestWarmBackoffConcurrentSafe(t *testing.T) {
	b := newWarmBackoff()
	now := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				k := fmt.Sprintf("k-%d-%d", id, j%10)
				b.fail(k, now)
				_ = b.blocked(k, now)
				if j%5 == 0 {
					b.ok(k)
				}
			}
		}(i)
	}
	wg.Wait()
	if b.size() > warmBackoffMaxEntries {
		t.Fatalf("并发后超上限：%d", b.size())
	}
}

// TestReadmeStoreCategoryQuota README 与 preview 分桶配额：
// 各自越界只淘汰本类别最旧条目，互不跨类删除。
func TestReadmeStoreCategoryQuota(t *testing.T) {
	st := newReadmeStore(t.TempDir())
	st.mu.Lock()
	for i := 0; i < readmeDiskMax+5; i++ {
		st.index[fmt.Sprintf("readme2|u%d", i)] = readmeDiskRef{File: "missing", TS: int64(i)}
	}
	for i := 0; i < 10; i++ {
		st.index[fmt.Sprintf("preview|p%d", i)] = readmeDiskRef{File: "missing", TS: int64(1000 + i)}
	}
	st.evictDiskCategoryLocked(false, readmeDiskMax)
	count := func(prefix string) int {
		n := 0
		for k := range st.index {
			if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
				n++
			}
		}
		return n
	}
	if got := count("readme2|"); got != readmeDiskMax {
		t.Fatalf("README 配额后应剩 %d，实际 %d", readmeDiskMax, got)
	}
	if _, ok := st.index["readme2|u5"]; !ok {
		t.Fatal("应保留最新 README（u5）")
	}
	if _, ok := st.index["readme2|u0"]; ok {
		t.Fatal("应淘汰最旧 README（u0）")
	}
	if got := count("preview|"); got != 10 {
		t.Fatalf("README 淘汰不得跨类删除 preview：剩 %d/10", got)
	}
	for i := 10; i < previewDiskMax+20; i++ {
		st.index[fmt.Sprintf("preview|p%d", i)] = readmeDiskRef{File: "missing", TS: int64(1000 + i)}
	}
	st.evictDiskCategoryLocked(true, previewDiskMax)
	if got := count("preview|"); got != previewDiskMax {
		t.Fatalf("preview 配额后应剩 %d，实际 %d", previewDiskMax, got)
	}
	if got := count("readme2|"); got != readmeDiskMax {
		t.Fatalf("preview 淘汰不得跨类删除 README：剩 %d/%d", got, readmeDiskMax)
	}
	st.mu.Unlock()
}
