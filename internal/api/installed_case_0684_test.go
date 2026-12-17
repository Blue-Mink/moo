//go:build linux

package api

// 0.6.684 已装名大小写一致性（API 侧）：官方通道安装验证与自动更新
// 失败标记（blockedReason）大小写不敏感。

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"moo/internal/platform"
)

func TestVerifyPanelInstalledCaseInsensitive0684(t *testing.T) {
	lis, err := net.Listen("unix", filepath.Join(t.TempDir(), "d.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any = map[string]any{}
		if r.URL.Path == "/rpc/v1/app/installed" {
			data = map[string]any{"total": 1, "list": []any{
				map[string]any{"appName": "Gitea", "version": "1.2.3", "status": "running"},
			}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
	})}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() { _ = srv.Close(); _ = lis.Close() })
	platform.SetDaemonSocketForTest(lis.Addr().String())
	t.Cleanup(func() { platform.SetDaemonSocketForTest("/var/run/com.trim.app.center.sock") })

	s := &Server{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, q := range []string{"gitea", "GITEA", "Gitea"} {
		if err := s.verifyPanelInstalled(ctx, q); err != nil {
			t.Fatalf("verifyPanelInstalled(%q) 应大小写不敏感命中: %v", q, err)
		}
	}
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if err := s.verifyPanelInstalled(cctx, "other"); err == nil {
		t.Fatal("未安装名不应验证通过")
	}
}

func TestBlockedReasonCaseInsensitiveMap0684(t *testing.T) {
	// autoUpdate 生成的 autoFailed 用小写键，目录条目名可能不同大小写。
	if got := blockedReason("Gitea", map[string]bool{"gitea": true}); got == "" {
		t.Fatal("小写键应命中大小写不同的目录名")
	}
	if got := blockedReason("1Panel", map[string]bool{"1Panel": true}); got == "" {
		t.Fatal("精确键行为应保持不变")
	}
	if got := blockedReason("other", map[string]bool{"gitea": true}); got != "" {
		t.Fatalf("未命中不应返回原因，实际 %q", got)
	}
}
