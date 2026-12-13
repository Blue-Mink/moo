package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 0.6.580 软过期 + stale-while-revalidate 用例（README_CACHE_SWR）。
//
// 说明：测试统一用 "/r" 作为 README 路径——readmeCandidateURLs 对 ".md"
// 结尾的地址会追加大小写变体候选，竞速会打两次上游；"r" 只有单候选，
// 计数器才能精确代表「重验了几次」。

// swrAge 把已缓存的 key 做旧：内容仍可命中，但 at / 磁盘 TS 前移 age。
func swrAge(t *testing.T, st *readmeStore, key string, age time.Duration) {
	t.Helper()
	old := time.Now().Add(-age)
	st.mu.Lock()
	if e, ok := st.mem[key]; ok {
		e.at = old
		e.expires = time.Now().Add(readmeMemTTL)
		st.mem[key] = e
	}
	if r, ok := st.index[key]; ok {
		r.TS = old.Unix()
		st.index[key] = r
	}
	st.mu.Unlock()
}

// swrWaitBody 轮询等缓存正文变成 want（后台重验是异步的，不能同步断言）。
func swrWaitBody(t *testing.T, st *readmeStore, key, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, _, ok, _ := st.GetMeta(key); ok && strings.Contains(string(b), want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, _, ok, _ := st.GetMeta(key)
	t.Fatalf("等不到重验结果 %q（当前 ok=%v body=%q）", want, ok, string(b))
}

// swrServer 计数型上游：每次请求 +1，返回 body。
func swrServer(t *testing.T, hits *atomic.Int32, body string, delay time.Duration) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if delay > 0 {
			time.Sleep(delay)
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// 用例 1：未超软过期 → 命中缓存直接出，不触发任何 fetch。
func TestReadmeSWR_FreshNoReval_0580(t *testing.T) {
	var hits atomic.Int32
	srv := swrServer(t, &hits, "# fresh", 0)
	s := &Server{}
	u := srv.URL + "/r"
	st := s.readmeStore()
	st.Put("readme2|"+u, []byte("# cached"), "text/markdown")

	rec := httptest.NewRecorder()
	if served, _ := s.serveReadmeURL(rec, httptest.NewRequest(http.MethodGet, "/asset", nil), u, false); !served {
		t.Fatal("应命中缓存")
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("未软过期不应重验，fetch 次数=%d", got)
	}
	if !strings.Contains(rec.Body.String(), "# cached") {
		t.Fatalf("应出缓存内容: %q", rec.Body.String())
	}
}

// 用例 2（反向验证锚点）：超软过期 → 重验一次、内容更新；第二次命中新内容不再 fetch。
func TestReadmeSWR_StaleRevalUpdates_0580(t *testing.T) {
	var hits atomic.Int32
	srv := swrServer(t, &hits, "# new-content", 0)
	s := &Server{}
	u := srv.URL + "/r"
	key := "readme2|" + u
	st := s.readmeStore()
	st.Put(key, []byte("# old-content"), "text/markdown")
	swrAge(t, st, key, 2*readmeSoftTTL)

	rec := httptest.NewRecorder()
	if served, _ := s.serveReadmeURL(rec, httptest.NewRequest(http.MethodGet, "/asset", nil), u, false); !served {
		t.Fatal("软过期仍应出内容")
	}
	// 非阻塞语义：本次请求**立即**返回旧内容 + X-Readme-Stale 头（前端据此补刷）。
	if rec.Header().Get("X-Readme-Stale") != "1" {
		t.Fatalf("软过期命中应带 X-Readme-Stale 头，实际头=%q", rec.Header().Get("X-Readme-Stale"))
	}
	if !strings.Contains(rec.Body.String(), "# old-content") {
		t.Fatalf("本次应秒出旧内容（不阻塞），实际: %q", rec.Body.String())
	}
	// 后台重验完成后缓存换成新内容。
	swrWaitBody(t, st, key, "# new-content")
	if got := hits.Load(); got != 1 {
		t.Fatalf("软过期应重验 1 次，实际 %d", got)
	}

	rec2 := httptest.NewRecorder()
	if served, _ := s.serveReadmeURL(rec2, httptest.NewRequest(http.MethodGet, "/asset", nil), u, false); !served {
		t.Fatal("第二次应命中缓存")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("新内容未超软过期，不应再 fetch；实际 %d", got)
	}
	if rec2.Header().Get("X-Readme-Stale") != "" {
		t.Fatalf("新内容不应再带 X-Readme-Stale 头")
	}
	if !strings.Contains(rec2.Body.String(), "# new-content") {
		t.Fatalf("第二次应出缓存的新内容: %q", rec2.Body.String())
	}
}

// 用例 3：并发 5 个请求同时打软过期 key → single-flight，fetch 只发生 1 次。
func TestReadmeSWR_ConcurrentSingleFlight_0580(t *testing.T) {
	var hits atomic.Int32
	srv := swrServer(t, &hits, "# new", 100*time.Millisecond)
	s := &Server{}
	u := srv.URL + "/r"
	key := "readme2|" + u
	st := s.readmeStore()
	st.Put(key, []byte("# old"), "text/markdown")
	swrAge(t, st, key, 2*readmeSoftTTL)

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			s.serveReadmeURL(rec, httptest.NewRequest(http.MethodGet, "/asset", nil), u, false)
		}()
	}
	wg.Wait()
	swrWaitBody(t, st, key, "# new") // 等后台那一轮跑完
	if got := hits.Load(); got != 1 {
		t.Fatalf("single-flight 失效：5 并发的 fetch 次数=%d，期望 1", got)
	}
}

// 用例 4：重验失败 → 仍出旧内容、时刻不推进（下次可重试）、不写负缓存。
func TestReadmeSWR_FetchFailKeepsOld_0580(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	s := &Server{}
	u := srv.URL + "/r"
	key := "readme2|" + u
	st := s.readmeStore()
	st.Put(key, []byte("# old-kept"), "text/markdown")
	swrAge(t, st, key, 2*readmeSoftTTL)

	rec := httptest.NewRecorder()
	if served, dead := s.serveReadmeURL(rec, httptest.NewRequest(http.MethodGet, "/asset", nil), u, false); !served || dead {
		t.Fatalf("重验失败应回退旧缓存: served=%v dead=%v", served, dead)
	}
	if !strings.Contains(rec.Body.String(), "# old-kept") {
		t.Fatalf("应出旧内容: %q", rec.Body.String())
	}
	// 后台重验（异步）：等它真打了一次且失败。
	deadline := time.Now().Add(3 * time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if hits.Load() == 0 {
		t.Fatal("应尝试过一次重验")
	}
	time.Sleep(100 * time.Millisecond) // 等失败分支收尾
	if st.IsNegative(key) {
		t.Fatal("瞬态失败不得写负缓存")
	}
	if _, _, ok, stale := st.GetMeta(key); !ok || !stale {
		t.Fatal("失败时时刻不应推进（仍应为软过期）")
	}
	// 失败退避：退避窗内的下一次请求不得再打上游；但正文仍是旧内容，
	// 0.6.667 起必须继续带 X-Readme-Stale（前端据此继续补刷）。
	before := hits.Load()
	rec2 := httptest.NewRecorder()
	if served, _ := s.serveReadmeURL(rec2, httptest.NewRequest(http.MethodGet, "/asset", nil), u, false); !served {
		t.Fatal("退避期间仍应命中旧缓存")
	}
	if got := hits.Load(); got != before {
		t.Fatalf("退避窗内不应再打上游：before=%d after=%d", before, got)
	}
	if rec2.Header().Get("X-Readme-Stale") != "1" {
		t.Fatalf("退避期间正文仍是旧内容，应继续带 X-Readme-Stale 头，实际=%q",
			rec2.Header().Get("X-Readme-Stale"))
	}
	if cc := rec2.Header().Get("Cache-Control"); cc != "no-cache, max-age=0" {
		t.Fatalf("旧内容 Cache-Control=%q，期望 no-cache, max-age=0", cc)
	}
}

// 用例 5：Reset() 后内存层与磁盘索引都失效（清缓存联动的基础）。
func TestReadmeSWR_ResetClears_0580(t *testing.T) {
	dir := t.TempDir()
	st := newReadmeStore(dir)
	st.Put("readme2|x", []byte("# x"), "text/markdown")
	st.Flush()
	if _, _, ok := st.Get("readme2|x"); !ok {
		t.Fatal("写入后应能读到")
	}
	st.Reset()
	if _, _, ok := st.Get("readme2|x"); ok {
		t.Fatal("Reset 后内存层/索引仍命中")
	}
	st.Flush() // 落空索引，模拟清缓存后的持久态
	if _, _, ok := newReadmeStore(dir).Get("readme2|x"); ok {
		t.Fatal("Reset 落盘后新实例仍命中")
	}
	stm := st.Stats()
	if n, _ := stm["mem_entries"].(int); n != 0 {
		t.Fatalf("Reset 后 mem_entries=%d", n)
	}
}

// 用例 6：serveReadme 协商缓存——正确 If-None-Match → 304 无正文；
// 错误 ETag → 200 且 max-age=300。
func TestServeReadme_Etag304_0580(t *testing.T) {
	body := []byte("# etag-body\n")
	rec := httptest.NewRecorder()
	serveReadme(rec, httptest.NewRequest(http.MethodGet, "/asset", nil), body, "text/markdown", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("首次应 200，实际 %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=300" {
		t.Fatalf("Cache-Control=%q，期望 public, max-age=300", cc)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("缺少 ETag")
	}
	// 0.6.667：stale=true 时不得带 max-age（否则浏览器本地副本挡住补刷）。
	recS := httptest.NewRecorder()
	serveReadme(recS, httptest.NewRequest(http.MethodGet, "/asset", nil), body, "text/markdown", "", true)
	if cc := recS.Header().Get("Cache-Control"); cc != "no-cache, max-age=0" {
		t.Fatalf("stale 响应 Cache-Control=%q，期望 no-cache, max-age=0", cc)
	}
	if recS.Header().Get("ETag") != etag {
		t.Fatal("stale 与 fresh 的 ETag 必须一致（避免无意义重传）")
	}
	req := httptest.NewRequest(http.MethodGet, "/asset", nil)
	req.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	serveReadme(rec2, req, body, "text/markdown", "", false)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("命中 ETag 应 304，实际 %d", rec2.Code)
	}
	if rec2.Body.Len() != 0 {
		t.Fatalf("304 不应写正文: %q", rec2.Body.String())
	}
	req3 := httptest.NewRequest(http.MethodGet, "/asset", nil)
	req3.Header.Set("If-None-Match", `W/"deadbeef"`)
	rec3 := httptest.NewRecorder()
	serveReadme(rec3, req3, body, "text/markdown", "", false)
	if rec3.Code != http.StatusOK || rec3.Body.Len() == 0 {
		t.Fatalf("ETag 不匹配应 200 且有正文: code=%d len=%d", rec3.Code, rec3.Body.Len())
	}
}
