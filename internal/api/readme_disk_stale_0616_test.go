package api

import (
	"bytes"
	"testing"
	"time"
)

// 0.6.616（审计缺口）：SWR 的磁盘层软过期此前没有独立用例。
// 构造「大 README 只落磁盘、内存无条目」→ 索引 TS 拨到 2 小时前 →
// GetMeta 必须命中旧正文且 stale=true（前端据此触发后台重验）。
func TestReadmeSWR_DiskStaleAfterMemMiss_0616(t *testing.T) {
	dir := t.TempDir()
	st := newReadmeStore(dir)
	key := "readme2|http://disk.local/stale"
	big := bytes.Repeat([]byte("x"), readmeMemEntryMax+1024)
	st.Put(key, big, "text/markdown")

	st.mu.Lock()
	if _, inMem := st.mem[key]; inMem {
		st.mu.Unlock()
		t.Fatalf("大小 %d 的条目不应留在内存层（用例前提失效）", len(big))
	}
	ref, ok := st.index[key]
	if !ok {
		st.mu.Unlock()
		t.Fatal("索引里没有条目")
	}
	ref.TS = time.Now().Add(-2 * time.Hour).Unix()
	st.index[key] = ref
	st.mu.Unlock()

	body, ct, ok, stale := st.GetMeta(key)
	if !ok || ct == "" || len(body) != len(big) {
		t.Fatalf("磁盘层应命中: ok=%v ct=%q len=%d", ok, ct, len(body))
	}
	if !stale {
		t.Fatal("磁盘 TS 已超软过期窗口，stale 应为 true（否则不会触发后台重验）")
	}
}
