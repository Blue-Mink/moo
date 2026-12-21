package api

// issue39_warm_wiring_test.go — 预热接线护栏（纯收益版）：
// ① 不截断条目（30 个 pending 全解析）；② 预热允许 FPK 兜底；
// ③ 失败项进入 warm 退避下一轮跳过，成功即清除。

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"moo/internal/source"
)

func TestIssue39_WarmIconsPassNoTruncateAndBackoff(t *testing.T) {
	resetWarmBackoffForTest()
	oldResolve := warmIconResolve
	defer func() { warmIconResolve = oldResolve }()

	var calls int32
	var fpkEligible int32
	warmIconResolve = func(s *Server, _ context.Context, a *source.App) ([]byte, string, error) {
		atomic.AddInt32(&calls, 1)
		if iconFPKFallbackEligible(a) {
			atomic.AddInt32(&fpkEligible, 1)
		}
		if a.Name == "warm39-fail" {
			return nil, "", errors.New("simulated transient failure")
		}
		s.iconStore().Put(iconCacheKey(a), []byte("icon"), "image/png")
		return []byte("icon"), "image/png", nil
	}

	suffix := fmt.Sprintf("warm39-%d", time.Now().UnixNano())
	apps := make([]*source.App, 30)
	for i := range apps {
		name := fmt.Sprintf("%s-%02d", suffix, i)
		if i == 0 {
			name = "warm39-fail"
		}
		apps[i] = &source.App{
			Source: "warm-test", Name: name, Version: "1.0.0",
			IconURL: "http://example.invalid/i.png", DownloadURL: "http://example.invalid/a.fpk", SizeBytes: 1 << 20,
		}
	}
	s := &Server{}
	hit, pending := s.warmIconsPassApps(context.Background(), 5*time.Second, apps)
	if got := atomic.LoadInt32(&calls); got != 30 {
		t.Fatalf("不得截断：30 个 pending 应解析 30 次，实际 %d", got)
	}
	if got := atomic.LoadInt32(&fpkEligible); got != 30 {
		t.Fatalf("预热应允许 FPK 兜底：期望 30 个可兜底，实际 %d", got)
	}
	if hit != 29 || pending != 30 {
		t.Fatalf("hit/pending = %d/%d, want 29/30", hit, pending)
	}

	// 第二轮：29 个成功已缓存跳过 + 1 个失败在 warm 退避中跳过 → 无新解析。
	if _, _ = s.warmIconsPassApps(context.Background(), 5*time.Second, apps); atomic.LoadInt32(&calls) != 30 {
		t.Fatalf("第二轮不应重复解析：calls=%d", atomic.LoadInt32(&calls))
	}
	// 成功即清除退避：手动清除失败项后，下一轮会重试它（仅 1 次）。
	warmBackoffOK(iconCacheKey(apps[0]))
	if _, _ = s.warmIconsPassApps(context.Background(), 5*time.Second, apps); atomic.LoadInt32(&calls) != 31 {
		t.Fatalf("清除退避后应只重试失败项 1 次：calls=%d", atomic.LoadInt32(&calls))
	}
}
