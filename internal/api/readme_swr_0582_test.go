package api

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 0.6.583 缺陷 1/2 回归用例（复测 0.6.582 时由盲点探针实锤）。
//  缺陷 1：清缓存（Reset）× 在途后台重验 → 结果被写回并续期。
//  缺陷 2：>readmeMemEntryMax 的 README 不进内存 → 失败退避只看 mem 时失效。

// 缺陷 1：Reset 之后，先前发起的重验结果必须被丢弃。
func TestReadmeSWR_ResetDiscardsInflight_0582(t *testing.T) {
	st := newReadmeStore("")
	key := "readme2|http://blind.local/r"
	st.Put(key, []byte("old"), "text/markdown")

	started := make(chan struct{})
	release := make(chan struct{})
	if !st.Revalidate(key, func(ctx context.Context) ([]byte, string, bool) {
		close(started)
		<-release
		return []byte("reval-result"), "text/markdown", true
	}) {
		t.Fatal("应发起重验")
	}
	<-started
	st.Reset()
	close(release)
	time.Sleep(300 * time.Millisecond)
	if b, _, ok := st.Get(key); ok {
		t.Fatalf("清缓存后在途重验仍写回缓存：ok=%v body=%q", ok, string(b))
	}
}

// 缺陷 2：只落磁盘的大 README 也要吃到失败退避。
func TestReadmeSWR_LargeEntryBackoff_0582(t *testing.T) {
	st := newReadmeStore(t.TempDir())
	key := "readme2|http://blind.local/big"
	big := bytes.Repeat([]byte("x"), readmeMemEntryMax+4096)
	st.Put(key, big, "text/markdown")
	st.mu.Lock()
	_, inMem := st.mem[key]
	_, inIndex := st.index[key]
	st.mu.Unlock()
	if inMem || !inIndex {
		t.Fatalf("前提不成立：inMem=%v inIndex=%v", inMem, inIndex)
	}
	var hits int32
	fail := func(ctx context.Context) ([]byte, string, bool) {
		atomic.AddInt32(&hits, 1)
		return nil, "", false
	}
	for i := 0; i < 3; i++ {
		st.Revalidate(key, fail)
		time.Sleep(150 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("大 README 失败退避未生效：上游被打了 %d 次（期望 1）", got)
	}
}

// 清缓存应同时清掉退避状态（用户点「清缓存」后允许立刻重拉）。
func TestReadmeSWR_ResetClearsBackoff_0582(t *testing.T) {
	st := newReadmeStore(t.TempDir())
	key := "readme2|http://blind.local/big2"
	st.Put(key, bytes.Repeat([]byte("y"), readmeMemEntryMax+4096), "text/markdown")
	var hits int32
	fail := func(ctx context.Context) ([]byte, string, bool) {
		atomic.AddInt32(&hits, 1)
		return nil, "", false
	}
	if !st.Revalidate(key, fail) {
		t.Fatal("首轮应发起重验")
	}
	time.Sleep(150 * time.Millisecond)
	if st.Revalidate(key, fail) {
		t.Fatal("退避窗内不应再次发起")
	}
	st.Reset()
	if !st.Revalidate(key, fail) {
		t.Fatal("清缓存后应允许立刻重验")
	}
	time.Sleep(150 * time.Millisecond)
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("hits=%d 期望 2", got)
	}
}

// 索引 JSON 向后兼容：新增 tr 字段可序列化，旧索引（无 tr）仍可解析。
func TestReadmeDiskRefTriedJSON_0582(t *testing.T) {
	raw := `{"f":"a.md","ct":"text/markdown","ts":1700000000}`
	var r readmeDiskRef
	if err := json.Unmarshal([]byte(raw), &r); err != nil || r.Tried != 0 {
		t.Fatalf("旧索引解析失败: %v tried=%d", err, r.Tried)
	}
	r.Tried = 1700000123
	out, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(out), `"tr":1700000123`) {
		t.Fatalf("tr 字段未落 JSON: %v %s", err, string(out))
	}
}
