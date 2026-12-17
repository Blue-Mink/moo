package pipeline

import (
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

// 0.6.684 身份一致性 guard 的补充用例：已装旧版→更新、包装函数、
// StageOnly 允许/失败传播与边界。

type fakeDaemon0684 struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeDaemon0684) record(p string) {
	f.mu.Lock()
	f.calls = append(f.calls, p)
	f.mu.Unlock()
}

func (f *fakeDaemon0684) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeDaemon0684) called(substr string) bool {
	for _, p := range f.snapshot() {
		if strings.Contains(p, substr) {
			return true
		}
	}
	return false
}

func startFakeDaemon0684(t *testing.T, dataFn func(path string) any) *fakeDaemon0684 {
	t.Helper()
	f := &fakeDaemon0684{}
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.record(r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": dataFn(r.URL.Path)})
	})}
	go func() { _ = srv.Serve(ln) }()
	platform.SetDaemonSocketForTest(sock)
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
		platform.SetDaemonSocketForTest("/var/run/com.trim.app.center.sock")
	})
	return f
}

type fixture0684 struct {
	dlDir, stDir, stagePath, sha string
}

func setupPipeline0684(t *testing.T, appName, version string) (*Pipeline, fixture0684) {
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
	fpk := filepath.Join(dlDir, appName+".fpk")
	writeFakeFpk0684(t, fpk, "appname = "+appName+"\nversion = "+version+"\n")
	sha, err := Sha256OfFile(fpk)
	if err != nil {
		t.Fatal(err)
	}
	stagePath := filepath.Join(base, "appcenter-downloads", appName+"-tpk")
	ensureStage0684(t, stagePath)
	cfg := &config.Config{Sources: []config.SourceRef{{Name: "testsrc", URL: "http://127.0.0.1:1/index.json"}}}
	m := source.NewManager(cfg)
	cachePath := filepath.Join(base, "cache.json")
	cache := map[string]any{"sources": map[string]any{"testsrc": map[string]any{
		"updated_at": "2026-01-01T00:00:00Z",
		"apps": map[string]any{appName: map[string]any{
			"name": appName, "source": "testsrc", "display_name": "测试应用",
			"version": version, "download_url": "http://127.0.0.1:1/" + appName + ".fpk", "sha256": sha,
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

func ensureStage0684(t *testing.T, stagePath string) {
	t.Helper()
	if err := os.MkdirAll(stagePath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagePath, "manifest"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func installedList0684(appName, version string) map[string]any {
	return map[string]any{
		"total": 1,
		"list": []any{map[string]any{
			"appName": appName, "version": version, "status": "stop",
		}},
	}
}

// 已装旧版 v1.0.0、源声明 v2.0.0 时走更新分支：manifest appname 不一致必须
// 在提交 update 之前被拒绝，且不调用任何 install/update 端点、清掉 -tpk。
func TestInstallUpdateRejectsManifestAppNameMismatch0684(t *testing.T) {
	pl, fx := setupPipeline0684(t, "fnmonitor", "2.0.0")
	daemon := startFakeDaemon0684(t, func(path string) any {
		switch path {
		case "/rpc/v1/app/installed":
			return installedList0684("fnmonitor", "1.0.0")
		case "/rpc/v1/download/task":
			return map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			return map[string]any{
				"status": 2, "appName": "fnmonitor.appstore", "version": "2.0.0",
				"name": "fnMonitor", "packageType": "fpk", "installed": true, "path": fx.stagePath,
			}
		}
		return map[string]any{}
	})
	err := pl.Install(context.Background(), "testsrc", "fnmonitor", nil)
	if err == nil || !strings.Contains(err.Error(), "身份不一致") ||
		!strings.Contains(err.Error(), "fnmonitor.appstore") || !strings.Contains(err.Error(), "fnmonitor") {
		t.Fatalf("已装旧版走更新时也应因身份不一致拒绝，实际: %v", err)
	}
	if !daemon.called("/rpc/v1/app/installed") || !daemon.called("/rpc/v1/download/status") {
		t.Fatalf("流程应走到已装检查与暂存，实际调用: %v", daemon.snapshot())
	}
	for _, bad := range []string{"/update/task", "/install/task", "/update/info", "/install/info"} {
		if daemon.called(bad) {
			t.Errorf("被拒后不应调用 %s，实际: %v", bad, daemon.snapshot())
		}
	}
	if _, statErr := os.Stat(fx.stagePath); !os.IsNotExist(statErr) {
		t.Errorf("被拒后暂存 -tpk 应已清理，statErr=%v", statErr)
	}
}

// InstallWithParams() 包装同样受 guard 保护；新装不一致被拒且清理 -tpk。
func TestInstallWithParamsWrapperRejectsManifestAppNameMismatch0684(t *testing.T) {
	pl, fx := setupPipeline0684(t, "fnmonitor", "2.0.0")
	daemon := startFakeDaemon0684(t, func(path string) any {
		switch path {
		case "/rpc/v1/app/installed":
			return map[string]any{"total": 0, "list": []any{}}
		case "/rpc/v1/download/task":
			return map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			return map[string]any{
				"status": 2, "appName": "fnmonitor.appstore", "version": "2.0.0",
				"name": "fnMonitor", "packageType": "fpk", "installed": false, "path": fx.stagePath,
			}
		}
		return map[string]any{}
	})
	params := []platform.WizardParam{{Key: "site_title", Value: "x"}}
	err := pl.InstallWithParams(context.Background(), "testsrc", "fnmonitor", params, nil)
	if err == nil || !strings.Contains(err.Error(), "身份不一致") {
		t.Fatalf("InstallWithParams 应因身份不一致拒绝，实际: %v", err)
	}
	if daemon.called("/install/task") || daemon.called("/update/task") {
		t.Errorf("不应提交安装/更新任务，实际: %v", daemon.snapshot())
	}
	if _, statErr := os.Stat(fx.stagePath); !os.IsNotExist(statErr) {
		t.Errorf("被拒后暂存 -tpk 应已清理，statErr=%v", statErr)
	}
}

// guard 放行路径：名称一致（忽略大小写）时继续进入升级向导阶段；
// 用损坏的 wizardContent 让 AutoFillWizardParams 立刻报错，证明"没被身份
// guard 拦截"且走的是更新通道（update/info），未提交 update/task。
func TestInstallUpdateAllowsMatchingIdentity0684(t *testing.T) {
	pl, fx := setupPipeline0684(t, "fnmonitor", "2.0.0")
	daemon := startFakeDaemon0684(t, func(path string) any {
		switch path {
		case "/rpc/v1/app/installed":
			return installedList0684("fnmonitor", "1.0.0")
		case "/rpc/v1/download/task":
			return map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			return map[string]any{
				"status": 2, "appName": "FNMonitor", "version": "2.0.0",
				"name": "fnMonitor", "packageType": "fpk", "installed": true, "path": fx.stagePath,
			}
		case "/rpc/v1/update/info":
			return map[string]any{"wizardInfo": map[string]any{
				"hasWizard": true, "wizardContent": "broken",
			}}
		}
		return map[string]any{}
	})
	err := pl.InstallWithOptions(context.Background(), "testsrc", "fnmonitor", InstallOptions{}, nil)
	if err == nil {
		t.Fatal("损坏的 wizardContent 应报错")
	}
	if strings.Contains(err.Error(), "身份不一致") {
		t.Fatalf("大小写差异不应触发身份拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), "解析向导定义失败") {
		t.Fatalf("期望进入升级向导解析阶段，实际: %v", err)
	}
	if !daemon.called("/rpc/v1/update/info") {
		t.Fatalf("应进入升级分支查询 update/info，实际: %v", daemon.snapshot())
	}
	if daemon.called("/rpc/v1/update/task") || daemon.called("/rpc/v1/install/task") {
		t.Errorf("前序失败不应提交任务，实际: %v", daemon.snapshot())
	}
	if _, statErr := os.Stat(fx.stagePath); statErr != nil {
		t.Errorf("非身份拒绝的失败路径应保留 -tpk 供平台重试，statErr=%v", statErr)
	}
}

// StageOnly：大小写不同但等价 → 放行并返回暂存包；成功时不清理 -tpk。
func TestStageOnlyMatchingIdentityAllowed0684(t *testing.T) {
	pl, fx := setupPipeline0684(t, "gitea", "1.2.3")
	daemon := startFakeDaemon0684(t, func(path string) any {
		switch path {
		case "/rpc/v1/app/installed":
			return map[string]any{"total": 0, "list": []any{}}
		case "/rpc/v1/download/task":
			return map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			return map[string]any{
				"status": 2, "appName": "Gitea", "version": "1.2.3",
				"name": "Gitea", "packageType": "fpk", "installed": false, "path": fx.stagePath,
			}
		}
		return map[string]any{}
	})
	staged, err := pl.StageOnly(context.Background(), "testsrc", "gitea", nil)
	if err != nil {
		t.Fatalf("身份一致（忽略大小写）应放行，实际: %v", err)
	}
	if staged == nil || staged.AppName != "Gitea" || staged.Version != "1.2.3" {
		t.Fatalf("返回的暂存包不符: %+v", staged)
	}
	if _, statErr := os.Stat(fx.stagePath); statErr != nil {
		t.Errorf("StageOnly 成功不应清理 -tpk，statErr=%v", statErr)
	}
	if daemon.called("/install/task") || daemon.called("/update/task") {
		t.Errorf("StageOnly 不应提交任务，实际: %v", daemon.snapshot())
	}
}

// StageOnly：StageFpk 失败错误应原样传播（nil 包 + 可读错误）。
func TestStageOnlyPropagatesStageFailure0684(t *testing.T) {
	pl, _ := setupPipeline0684(t, "demo", "1.0.0")
	startFakeDaemon0684(t, func(path string) any {
		switch path {
		case "/rpc/v1/app/installed":
			return map[string]any{"total": 0, "list": []any{}}
		case "/rpc/v1/download/task":
			return map[string]any{"downloadTaskId": "dl-0684"}
		case "/rpc/v1/download/status":
			return map[string]any{"status": 3, "message": "解包失败"}
		}
		return map[string]any{}
	})
	staged, err := pl.StageOnly(context.Background(), "testsrc", "demo", nil)
	if staged != nil || err == nil {
		t.Fatalf("StageFpk 失败应返回 nil 包与错误，实际 staged=%+v err=%v", staged, err)
	}
	if !strings.Contains(err.Error(), "暂存失败") || !strings.Contains(err.Error(), "解包失败") {
		t.Fatalf("错误文案应包含暂存失败与平台消息: %v", err)
	}
}

// checkStagedAppIdentity 边界：纯空白视为缺省不误杀；不同名仍拒绝且点出双方。
func TestCheckStagedAppIdentityExtraEdges0684(t *testing.T) {
	cases := []struct {
		name     string
		app, pkg string
		wantErr  bool
	}{
		{"源名纯空白", "   ", "demo", false},
		{"包名纯空白", "demo", " \t ", false},
		{"两侧都空白", "  ", "  ", false},
		{"带空白的大小写等价", " Gitea ", "gitea", false},
		{"内部空格不等价", "Git ea", "gitea", true},
		{"前缀附加不同名", "fnmonitor", "fnmonitor2", true},
	}
	for _, c := range cases {
		err := checkStagedAppIdentity(&source.App{Name: c.app}, &platform.StagedPackage{AppName: c.pkg})
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err=%v wantErr=%v", c.name, err, c.wantErr)
		}
		if c.wantErr && err != nil {
			if !strings.Contains(err.Error(), "身份不一致") {
				t.Errorf("%s: 缺少关键文案: %v", c.name, err)
			}
			if strings.Contains(err.Error(), "源条目应用名为  ") {
				t.Errorf("%s: 错误文案应使用去空白后的名字: %v", c.name, err)
			}
		}
	}
}
