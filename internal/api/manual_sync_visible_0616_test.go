package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"moo/internal/config"
	"moo/internal/source"
)

// 0.6.616（B2）：手动同步（POST /api/sources/{id}/sync）失败必须可见。
//
// 缺陷：失败只回 HTTP 502（前端弹一次错），源的 last_error 不动 —— 用户回到
// 源列表看不出异常。修复后失败写 last_error/last_error_at 并经 /api/sources 输出。
//
// 红线（用户令「宁可漏停不可错停」）：手动同步是用户动作，**不得**推进
// fail_streak / first_fail_at，否则点几次「刷新」就能把源送进自动停用门槛。
func TestManualSyncFailureVisible_0616(t *testing.T) {
	var broken atomic.Bool
	idx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"demo":{"version":"1.0.0","display_name":"演示",` +
			`"download_url":"https://example.com/demo.fpk"}}`))
	}))
	t.Cleanup(idx.Close)

	cfg := &config.Config{}
	m := source.NewManager(cfg)
	if _, err := m.AddSource("tst", idx.URL+"/fnpack.json"); err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	t.Cleanup(m.WaitCareFlush)
	s := &Server{Src: m, Cfg: cfg}

	sync := func() int {
		req := httptest.NewRequest(http.MethodPost, "/api/sources/tst/sync", nil)
		req.SetPathValue("id", "tst")
		rec := httptest.NewRecorder()
		s.syncSource(rec, req)
		return rec.Code
	}

	// 1) 健康源手动同步：200，且不得留 last_error
	if code := sync(); code != http.StatusOK {
		t.Fatalf("健康源手动同步应 200, got %d", code)
	}
	if st := m.Sources()[0]; st.LastError != "" {
		t.Fatalf("成功后不应留 last_error, got %q", st.LastError)
	}

	// 2) 上游转 404 → 手动同步失败：502 + last_error 可见 + fail_streak 仍 0
	broken.Store(true)
	if code := sync(); code != http.StatusBadGateway {
		t.Fatalf("失败同步应 502, got %d", code)
	}
	st := m.Sources()[0]
	if st.FailStreak != 0 {
		t.Fatalf("手动同步失败不得推进 fail_streak（红线）, got %d", st.FailStreak)
	}
	if !strings.Contains(st.LastError, "404") {
		t.Fatalf("源状态 last_error 应含 404（可见）, got %q", st.LastError)
	}
	// /api/sources 的输出形态（sourceEntry）同样必须带出来，且 JSON 里有该键。
	e := s.sourceEntry(st)
	if !strings.Contains(e.LastError, "404") {
		t.Fatalf("/api/sources last_error 应可见, got %q", e.LastError)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"last_error"`) {
		t.Fatalf("JSON 应含 last_error 键: %s", raw)
	}
	if e.FailStreak != 0 {
		t.Fatalf("JSON fail_streak 应仍为 0, got %d", e.FailStreak)
	}

	// 3) 上游恢复 → 再手动同步成功：陈旧 last_error 必须清掉
	broken.Store(false)
	if code := sync(); code != http.StatusOK {
		t.Fatalf("恢复后手动同步应 200, got %d", code)
	}
	st = m.Sources()[0]
	if st.LastError != "" {
		t.Fatalf("同步成功后 last_error 应清空, got %q", st.LastError)
	}
	if st.FailStreak != 0 {
		t.Fatalf("同步成功只动可观测字段，fail_streak 应仍为 0, got %d", st.FailStreak)
	}
}
