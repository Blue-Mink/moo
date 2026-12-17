package pipeline

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"moo/internal/config"
	"moo/internal/platform"
	"moo/internal/source"
)

func TestCheckStagedAppIdentity0684(t *testing.T) {
	cases := []struct {
		name    string
		appName string
		staged  string
		wantErr bool
	}{
		{"改名包被拒", "fnmonitor", "fnmonitor.appstore", true},
		{"完全一致放行", "demo", "demo", false},
		{"大小写差异放行", "gitea", "Gitea", false},
		{"首尾空白忽略", " demo ", "demo", false},
		{"空字段不误杀", "demo", "", false},
		{"空源名不误杀", "", "demo", false},
	}
	for _, c := range cases {
		err := checkStagedAppIdentity(&source.App{Name: c.appName}, &platform.StagedPackage{AppName: c.staged})
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err=%v wantErr=%v", c.name, err, c.wantErr)
		}
		if c.wantErr && (err == nil ||
			!strings.Contains(err.Error(), "fnmonitor") ||
			!strings.Contains(err.Error(), "fnmonitor.appstore") ||
			!strings.Contains(err.Error(), "身份不一致")) {
			t.Errorf("%s: 错误文案缺少关键信息: %v", c.name, err)
		}
	}
	if checkStagedAppIdentity(nil, &platform.StagedPackage{AppName: "x"}) != nil {
		t.Error("nil app 应返回 nil")
	}
	if checkStagedAppIdentity(&source.App{Name: "x"}, nil) != nil {
		t.Error("nil staged 应返回 nil")
	}
}

func writeFakeFpk0684(t *testing.T, path, manifest string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest", Mode: 0o644, Size: int64(len(manifest))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// 0.6.684：源条目 fnmonitor 指向 manifest appname=fnmonitor.appstore 的包时，
// 安装/更新与 StageOnly 都必须在暂存后立刻拒绝，且不得向平台提交任何
// install/update 任务；失败路径要清掉刚暂存的 -tpk。
func TestInstallRejectsManifestAppNameMismatch0684(t *testing.T) {
	base := t.TempDir()
	dlDir := filepath.Join(base, "downloads")
	stDir := filepath.Join(base, "staging")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fpk := filepath.Join(dlDir, "fnmonitor.fpk")
	writeFakeFpk0684(t, fpk, "appname = fnmonitor.appstore\nversion = 2.42.33\n")
	sha, err := Sha256OfFile(fpk)
	if err != nil {
		t.Fatal(err)
	}

	stagePath := filepath.Join(base, "appcenter-downloads", "fnmonitor-tpk")
	if err := os.MkdirAll(stagePath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagePath, "manifest"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var calls []string
	handler := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		mu.Unlock()
		var data any
		switch r.URL.Path {
		case "/rpc/v1/app/installed":
			data = map[string]any{"total": 0, "list": []any{}}
		case "/rpc/v1/download/task":
			data = map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			data = map[string]any{
				"status": 2, "appName": "fnmonitor.appstore", "version": "2.42.33",
				"name": "fnMonitor", "packageType": "fpk", "installed": true, "path": stagePath,
			}
		default:
			data = map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
	}
	sock := filepath.Join(base, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(handler)}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	defer func() { _ = ln.Close() }()
	platform.SetDaemonSocketForTest(sock)
	defer platform.SetDaemonSocketForTest("/var/run/com.trim.app.center.sock")

	cfg := &config.Config{Sources: []config.SourceRef{{Name: "testsrc", URL: "http://127.0.0.1:1/index.json"}}}
	m := source.NewManager(cfg)
	cachePath := filepath.Join(base, "cache.json")
	cache := map[string]any{"sources": map[string]any{"testsrc": map[string]any{
		"updated_at": "2026-01-01T00:00:00Z",
		"apps": map[string]any{"fnmonitor": map[string]any{
			"name": "fnmonitor", "source": "testsrc", "display_name": "飞牛监控",
			"version": "2.42.33", "download_url": "http://127.0.0.1:1/fnmonitor.fpk", "sha256": sha,
		}},
	}}}
	b, _ := json.Marshal(cache)
	if err := os.WriteFile(cachePath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if n := m.LoadCache(cachePath); n != 1 {
		t.Fatalf("LoadCache=%d", n)
	}
	pl := &Pipeline{Src: m, Downloads: dlDir, Staging: stDir}

	err = pl.InstallWithOptions(context.Background(), "testsrc", "fnmonitor", InstallOptions{}, nil)
	if err == nil || !strings.Contains(err.Error(), "身份不一致") {
		t.Fatalf("InstallWithOptions 应因 appname 不一致拒绝，实际: %v", err)
	}

	// StageOnly（向导/预下载路径）同样拒绝。
	if _, serr := pl.StageOnly(context.Background(), "testsrc", "fnmonitor", nil); serr == nil || !strings.Contains(serr.Error(), "身份不一致") {
		t.Fatalf("StageOnly 应同样拒绝，实际: %v", serr)
	}

	mu.Lock()
	got := append([]string(nil), calls...)
	mu.Unlock()
	for _, p := range got {
		if strings.Contains(p, "/install/") || strings.Contains(p, "/update/") {
			t.Errorf("不应提交安装/更新任务，实际调用: %v", got)
		}
	}
	if _, statErr := os.Stat(stagePath); !os.IsNotExist(statErr) {
		t.Errorf("被拒后暂存 -tpk 应已清理，statErr=%v", statErr)
	}
}
