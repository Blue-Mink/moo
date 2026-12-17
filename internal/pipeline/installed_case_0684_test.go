package pipeline

// 0.6.684 已装名大小写一致性：FindInstalled / verifyResult 与源条目+manifest
// 仅大小写不同的场景必须命中并走对分支（无需重复安装 / 版本交叉校验 / 验证）。

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"moo/internal/config"
	"moo/internal/source"
)

func setupInstalledCase0684(t *testing.T, sourceApp, manifestApp, sourceVersion, manifestVersion string) (*Pipeline, fixture0684) {
	t.Helper()
	base := t.TempDir()
	dlDir := filepath.Join(base, "downloads")
	stDir := filepath.Join(base, "staging")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fpk := filepath.Join(dlDir, sourceApp+".fpk")
	writeFakeFpk0684(t, fpk, "appname = "+manifestApp+"\nversion = "+manifestVersion+"\n")
	sha, err := Sha256OfFile(fpk)
	if err != nil {
		t.Fatal(err)
	}
	stagePath := filepath.Join(base, "appcenter-downloads", manifestApp+"-tpk")
	ensureStage0684(t, stagePath)
	cfg := &config.Config{Sources: []config.SourceRef{{Name: "testsrc", URL: "http://127.0.0.1:1/index.json"}}}
	m := source.NewManager(cfg)
	cachePath := filepath.Join(base, "cache.json")
	cache := map[string]any{"sources": map[string]any{"testsrc": map[string]any{
		"updated_at": "2026-01-01T00:00:00Z",
		"apps": map[string]any{sourceApp: map[string]any{
			"name": sourceApp, "source": "testsrc", "display_name": "测试应用",
			"version": sourceVersion, "download_url": "http://127.0.0.1:1/" + sourceApp + ".fpk", "sha256": sha,
		}},
	}}}
	b, _ := json.Marshal(cache)
	if err := os.WriteFile(cachePath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if n := m.LoadCache(cachePath); n != 1 {
		t.Fatalf("LoadCache=%d", n)
	}
	return &Pipeline{Src: m, Downloads: dlDir, Staging: stDir},
		fixture0684{dlDir: dlDir, stDir: stDir, stagePath: stagePath, sha: sha}
}

func fakeStageInstalled0684(t *testing.T, fx fixture0684, installedName, installedVer, stagedVer string) *fakeDaemon0684 {
	t.Helper()
	return startFakeDaemon0684(t, func(path string) any {
		switch path {
		case "/rpc/v1/app/installed":
			return installedList0684(installedName, installedVer)
		case "/rpc/v1/download/task":
			return map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			return map[string]any{
				"status": 2, "appName": "gitea", "version": stagedVer,
				"name": "Gitea", "packageType": "fpk", "installed": true, "path": fx.stagePath,
			}
		}
		return map[string]any{}
	})
}

// 已装 Gitea 2.0.0、staged gitea 2.0.0（大小写不同）→ 应命中 FindInstalled
// 并按「无需重复安装」返回，不提交任何 update/info 或 update/task。
func TestInstallDuplicateCaseInstalled0684(t *testing.T) {
	pl, fx := setupInstalledCase0684(t, "Gitea", "gitea", "3.0.0", "2.0.0")
	daemon := fakeStageInstalled0684(t, fx, "Gitea", "2.0.0", "2.0.0")
	var msgs []string
	progress := func(msg string, _ float64) { msgs = append(msgs, msg) }
	if err := pl.InstallWithOptions(context.Background(), "testsrc", "Gitea", InstallOptions{}, progress); err != nil {
		t.Fatalf("大小写不同的已装应用应命中重复安装保护，实际错误: %v", err)
	}
	if !strings.Contains(strings.Join(msgs, "\n"), "已安装 2.0.0，无需重复安装") {
		t.Fatalf("缺少「无需重复安装」进度，实际: %v", msgs)
	}
	if daemon.called("/rpc/v1/update/info") || daemon.called("/rpc/v1/update/task") || daemon.called("/rpc/v1/install/task") {
		t.Errorf("不应提交更新/安装调用，实际: %v", daemon.snapshot())
	}
	if _, err := os.Stat(fx.stagePath); !os.IsNotExist(err) {
		t.Errorf("重复安装短路后应清理 -tpk，statErr=%v", err)
	}
}

// staged gitea 1.5.0 低于已装 Gitea 2.0.0（大小写不同）→ FindInstalled 命中后
// 走「已安装 2.0.0，无需重复安装」短路，不提交更新（版本交叉校验生效）。
func TestInstallVersionCrossCheckCaseInstalled0684(t *testing.T) {
	pl, fx := setupInstalledCase0684(t, "Gitea", "gitea", "3.0.0", "1.5.0")
	daemon := startFakeDaemon0684(t, func(path string) any {
		switch path {
		case "/rpc/v1/app/installed":
			return installedList0684("Gitea", "2.0.0")
		case "/rpc/v1/download/task":
			return map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			return map[string]any{
				"status": 2, "appName": "gitea", "version": "1.5.0",
				"name": "Gitea", "packageType": "fpk", "installed": true, "path": fx.stagePath,
			}
		}
		return map[string]any{}
	})
	var msgs []string
	progress := func(msg string, _ float64) { msgs = append(msgs, msg) }
	if err := pl.InstallWithOptions(context.Background(), "testsrc", "Gitea", InstallOptions{}, progress); err != nil {
		t.Fatalf("已装版本更高应短路成功，实际: %v", err)
	}
	if !strings.Contains(strings.Join(msgs, "\n"), "已安装 2.0.0，无需重复安装") {
		t.Fatalf("缺少版本交叉校验短路进度，实际: %v", msgs)
	}
	if daemon.called("/rpc/v1/update/task") || daemon.called("/rpc/v1/update/info") {
		t.Errorf("版本不新不应提交更新，实际: %v", daemon.snapshot())
	}
	if _, err := os.Stat(fx.stagePath); !os.IsNotExist(err) {
		t.Errorf("短路后应清理 -tpk，statErr=%v", err)
	}
}

// verifyResult：已装 Gitea 2.0.0 对小写 staged gitea 2.0.0 的升级验证应通过。
func TestVerifyResultCaseInsensitive0684(t *testing.T) {
	startFakeDaemon0684(t, func(path string) any {
		if path == "/rpc/v1/app/installed" {
			return installedList0684("Gitea", "2.0.0")
		}
		return map[string]any{}
	})
	pl := &Pipeline{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := pl.verifyResult(ctx, "gitea", "2.0.0", true); err != nil {
		t.Fatalf("升级验证应大小写不敏感命中: %v", err)
	}
	if err := pl.verifyResult(ctx, "GITEA", "", false); err != nil {
		t.Fatalf("新装验证应大小写不敏感命中: %v", err)
	}
}
