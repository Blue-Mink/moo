//go:build linux

package platform

// 0.6.684 后端收口：已装应用身份查询统一大小写不敏感（daemon 记账名如
// Gitea 与源/面板请求名 gitea 允许仅大小写不同）。复用现有假 daemon 夹具。

import (
	"context"
	"testing"
	"time"
)

func TestInstalledIdentityCaseInsensitive0684(t *testing.T) {
	startDepPrecheckDaemon(t, []string{"Gitea"}, "", false)
	ctx := context.Background()

	// FindInstalled：不同大小写命中同一已装记录
	for _, q := range []string{"gitea", "GITEA", "Gitea"} {
		got, err := FindInstalled(ctx, q)
		if err != nil || got == nil {
			t.Fatalf("FindInstalled(%q) = %+v, %v; want 命中 Gitea", q, got, err)
		}
		if got.AppName != "Gitea" || got.Version != "1.0.0" {
			t.Fatalf("FindInstalled(%q) 返回记录不符: %+v", q, got)
		}
	}
	if got, err := FindInstalled(ctx, "gitea-other"); err != nil || got != nil {
		t.Fatalf("不匹配名应返回 nil, nil，实际 %+v, %v", got, err)
	}

	// SingleInstalled：同口径
	for _, q := range []string{"gitea", "GITEA"} {
		got, err := SingleInstalled(ctx, q)
		if err != nil || got == nil || got.AppName != "Gitea" {
			t.Fatalf("SingleInstalled(%q) = %+v, %v; want Gitea", q, got, err)
		}
	}
	if got, err := SingleInstalled(ctx, "other"); err != nil || got != nil {
		t.Fatalf("SingleInstalled 不匹配名应返回 nil, nil，实际 %+v, %v", got, err)
	}

	// VerifyInstalled：不同大小写成功
	vctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := VerifyInstalled(vctx, "gitea"); err != nil {
		t.Fatalf("VerifyInstalled(gitea) 应成功: %v", err)
	}
	if err := VerifyInstalled(vctx, "GITEA"); err != nil {
		t.Fatalf("VerifyInstalled(GITEA) 应成功: %v", err)
	}

	// 不匹配名不能假成功（已取消 ctx 应立即返回错误）
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if err := VerifyInstalled(cctx, "other"); err == nil {
		t.Fatal("VerifyInstalled 对未安装名不应返回 nil")
	}
}
