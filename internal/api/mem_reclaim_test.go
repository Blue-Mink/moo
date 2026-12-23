package api

// mem_reclaim_test.go —— B 项「预热后/空闲归还内存」定向单测。

import (
	"sync/atomic"
	"testing"
	"time"
)

// TestUIIdleForBoundaries 校验 uiIdleFor 的 5min/30min 边界、touchUI 恢复
// 活跃、lastUIRequest 优先于 StartedAt、以及 StartedAt 零值算活跃。
func TestUIIdleForBoundaries(t *testing.T) {
	// StartedAt 零值（单测构造）→ 按当前时刻算活跃
	s0 := &Server{}
	if s0.uiIdleFor(5*time.Minute) || s0.uiIdleFor(30*time.Minute) {
		t.Fatal("StartedAt 零值应按当前时刻算活跃")
	}
	// 以 StartedAt 为基线：10min → 已过 5min 门槛，未过 30min
	s1 := &Server{StartedAt: time.Now().Add(-10 * time.Minute)}
	if !s1.uiIdleFor(5 * time.Minute) {
		t.Fatal("启动 10min 应判定空闲 ≥5min")
	}
	if s1.uiIdleFor(30 * time.Minute) {
		t.Fatal("启动 10min 不应判定空闲 ≥30min")
	}
	// touchUI 立即恢复活跃
	s1.touchUI()
	if s1.uiIdleFor(5*time.Minute) || s1.uiIdleFor(30*time.Minute) {
		t.Fatal("touchUI 后应立即恢复活跃")
	}
	// lastUIRequest 优先于 StartedAt
	s2 := &Server{StartedAt: time.Now().Add(-2 * time.Hour)}
	s2.lastUIRequest.Store(time.Now().Add(-10 * time.Minute).Unix())
	if !s2.uiIdleFor(5 * time.Minute) {
		t.Fatal("距最近 UI 请求 10min 应判定空闲 ≥5min")
	}
	if s2.uiIdleFor(30 * time.Minute) {
		t.Fatal("距最近 UI 请求 10min 不应判定空闲 ≥30min")
	}
	// 超过 30min：两个门槛都满足，且 uiInactive 为真
	s3 := &Server{StartedAt: time.Now().Add(-31 * time.Minute)}
	if !s3.uiIdleFor(5*time.Minute) || !s3.uiIdleFor(30*time.Minute) || !s3.uiInactive() {
		t.Fatal("31min 无活动应判定空闲（5min/30min 均满足）")
	}
	// 5min 边界两侧（留 20s 余量避开 unix 秒截断）
	s4 := &Server{StartedAt: time.Now().Add(-5*time.Minute + 20*time.Second)}
	if s4.uiIdleFor(5 * time.Minute) {
		t.Fatal("4m40s 不应判定空闲 ≥5min")
	}
	s5 := &Server{StartedAt: time.Now().Add(-5*time.Minute - 20*time.Second)}
	if !s5.uiIdleFor(5 * time.Minute) {
		t.Fatal("5m20s 应判定空闲 ≥5min")
	}
}

// TestMemReclaimStubOnce 校验 reclaimMemory 走包级 freeOSMemory 缝：
// 单次调用恰好触发 stub 1 次。
func TestMemReclaimStubOnce(t *testing.T) {
	old := freeOSMemory
	defer func() { freeOSMemory = old }()
	var calls int32
	var inFlight int32
	freeOSMemory = func() {
		if atomic.AddInt32(&inFlight, 1) != 1 {
			t.Error("reclaimMemory 未串行化：进入时已有在途回收")
		}
		atomic.AddInt32(&calls, 1)
		atomic.AddInt32(&inFlight, -1)
	}
	s := &Server{}
	s.reclaimMemory("单测")
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("reclaimMemory 应恰好调用 stub 1 次，实际 %d", got)
	}
}

// TestUIIdleShouldReclaim 纯函数判定：UI 空闲门槛 / UI 活动变化 / 同一 UI
// 状态 6h 冷却。
func TestUIIdleShouldReclaim(t *testing.T) {
	now := time.Now()
	lastHour := now.Add(-time.Hour)
	// UI 未达到空闲门槛 → 永不归还（即使活动变化）
	if shouldIdleReclaim(false, 200, 100, lastHour, now) {
		t.Fatal("UI 未空闲达门槛不应归还")
	}
	// UI 活动自上次归还后发生变化 → 至多归还一次
	if !shouldIdleReclaim(true, 200, 100, lastHour, now) {
		t.Fatal("UI 活动变化后空闲应归还一次")
	}
	// 同一 UI 状态且距上次归还 <6h → 不重复归还
	if shouldIdleReclaim(true, 200, 200, now.Add(-5*time.Hour), now) {
		t.Fatal("同一 UI 状态未满 6h 不应重复归还")
	}
	// 同一 UI 状态满 6h → 可再归还一次
	if !shouldIdleReclaim(true, 200, 200, now.Add(-6*time.Hour), now) {
		t.Fatal("同一 UI 状态满 6h 应再归还一次")
	}
	// 刚归还且 UI 无变化（含从未有 UI 请求的 0 基线）→ 不归还
	if shouldIdleReclaim(true, 0, 0, now.Add(-time.Minute), now) {
		t.Fatal("刚归还后同一 UI 状态不应立刻重复归还")
	}
}
