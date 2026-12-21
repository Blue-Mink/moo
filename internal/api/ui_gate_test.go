package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestUIInactiveGate 0.6.312 B3/F6 活性门控判定：
// 启动 40min 无请求 = 不活跃；请求后立即恢复活跃；启动 10min 内算活跃
// （冷启动首轮预热不被门控）；StartedAt 零值（单测构造）算活跃。
func TestUIInactiveGate(t *testing.T) {
	s := &Server{StartedAt: time.Now().Add(-40 * time.Minute)}
	if !s.uiInactive() {
		t.Error("启动 40min 且无 UI 请求应判定不活跃")
	}
	s.touchUI()
	if s.uiInactive() {
		t.Error("UI 请求后应立即恢复活跃")
	}

	s2 := &Server{StartedAt: time.Now().Add(-10 * time.Minute)}
	if s2.uiInactive() {
		t.Error("启动 10min 内应算活跃（首轮预热保障）")
	}

	s3 := &Server{}
	if s3.uiInactive() {
		t.Error("StartedAt 零值应算活跃")
	}

	// 边界：恰好 30min 内活跃、超过则不活跃
	s4 := &Server{StartedAt: time.Now().Add(-uiInactiveGate + time.Minute)}
	if s4.uiInactive() {
		t.Error("29min 无访问仍算活跃")
	}
	s5 := &Server{StartedAt: time.Now().Add(-uiInactiveGate - time.Minute)}
	if !s5.uiInactive() {
		t.Error("31min 无访问应不活跃")
	}
}

// TestUITouch_Middleware issue #39 后的活性语义：只有页面入口/静态资源
// 触活；/api/status、/api/apps 等 API 轮询不再触活（否则 Moo Mate / 看门狗
// 等后台探针会把无人值守的 Moo 永久判为「UI 活跃」）。
func TestUITouch_Middleware(t *testing.T) {
	noop := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for _, p := range []string{"/api/status", "/api/apps", "/api/ui/not-a-heartbeat"} {
		s := &Server{StartedAt: time.Now().Add(-40 * time.Minute)}
		if !s.uiInactive() {
			t.Fatal("前提：40min 无访问应不活跃")
		}
		withUITouch(s, noop).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
		if !s.uiInactive() {
			t.Errorf("GET %s 不应触活 UI（后台探针不当作页面访问）", p)
		}
	}
	for _, p := range []string{"/", "/index.html", "/app/moo/", "/app/moo/assets/index-abc.js", "/favicon.ico"} {
		s := &Server{StartedAt: time.Now().Add(-40 * time.Minute)}
		withUITouch(s, noop).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
		if s.uiInactive() {
			t.Errorf("GET %s 应触活 UI（页面入口/静态资源）", p)
		}
	}
	// 非 GET/HEAD 即使路径命中静态资源也不触活（心跳走 handler 自己）。
	s := &Server{StartedAt: time.Now().Add(-40 * time.Minute)}
	withUITouch(s, noop).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil))
	if !s.uiInactive() {
		t.Error("POST / 不应触活")
	}
}
