package api

// fpk_icon_warm_budget_test.go —— C 项「后台预热单轮 FPK 下载预算」定向单测。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"moo/internal/source"
)

// TestFPKIconWarmBudgetTake 预算扣减：2 个 / 24MiB 限制，超字节拒绝且不扣减。
func TestFPKIconWarmBudgetTake(t *testing.T) {
	b := newFpkIconBudget()
	if !b.take(1 << 20) {
		t.Fatal("第 1 个包应允许")
	}
	if !b.take(10 << 20) {
		t.Fatal("第 2 个包（10MiB，总量 11MiB）应允许")
	}
	if b.take(1) {
		t.Fatal("次数预算 2 次用尽后应拒绝")
	}

	b2 := newFpkIconBudget()
	if !b2.take(20 << 20) {
		t.Fatal("20MiB 应在 24MiB 预算内")
	}
	if b2.take(5 << 20) {
		t.Fatal("剩余 4MiB 不足 5MiB 应拒绝")
	}
	if !b2.take(4 << 20) {
		t.Fatal("被拒绝的扣减不应消耗字节预算，4MiB 仍应允许")
	}
	if b2.take(1) {
		t.Fatal("字节预算用尽后应拒绝")
	}

	var nilBudget *fpkIconBudget
	if !nilBudget.take(1 << 30) {
		t.Fatal("nil 预算（按需请求）不受限")
	}
}

// TestFPKIconWarmBudgetLimitsDownloads 假下载端到端：带预热预算时连续 3 个
// 不同应用只有前 2 次真正请求下载，第 3 次被跳过且不写负缓存；随后用无预算
// context 请求第 3 个应能发起下载（按需不受限）。
func TestFPKIconWarmBudgetLimitsDownloads(t *testing.T) {
	var hits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = io.WriteString(w, "not-an-fpk") // 内容非法：解包必失败，仅验下载次数
	}))
	defer ts.Close()

	s := &Server{}
	suffix := fmt.Sprintf("warmbudget-%d", time.Now().UnixNano())
	apps := make([]*source.App, 3)
	for i := range apps {
		apps[i] = &source.App{
			Source:      suffix + "-src",
			Name:        fmt.Sprintf("%s-app%d", suffix, i),
			Version:     "1.0.0",
			IconURL:     "http://example.invalid/icon.png",
			DownloadURL: ts.URL,
			SizeBytes:   1 << 20,
		}
	}
	negKey := func(a *source.App) string {
		return "fpkicon|" + a.Source + "@" + a.Name + "@" + a.Version
	}

	ctx := withFpkIconBudget(context.Background(), newFpkIconBudget())
	for i := 0; i < 3; i++ {
		if _, _, ok := s.fpkIconFallback(ctx, apps[i]); ok {
			t.Fatalf("第 %d 个假包不应成功", i)
		}
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("预热预算 2 次：3 个不同应用应只下载 2 次，实际 %d", got)
	}
	if s.iconStore().IsNegative(negKey(apps[2])) {
		t.Fatal("预算用尽跳过不应写负缓存")
	}
	if !s.iconStore().IsNegative(negKey(apps[0])) {
		t.Fatal("真实下载失败（前 2 个）应照常写负缓存")
	}

	// 按需请求（无预算 context）不受限：第 3 个应能发起下载。
	if _, _, ok := s.fpkIconFallback(context.Background(), apps[2]); ok {
		t.Fatal("假包按需请求也不应成功")
	}
	if got := atomic.LoadInt32(&hits); got != 3 {
		t.Fatalf("按需请求应绕过预热预算发起下载，hits=%d want 3", got)
	}
}
