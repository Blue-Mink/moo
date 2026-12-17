//go:build linux

package api

// 0.6.685 已下载列表（listDownloads）已装态大小写残留回归。

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"moo/internal/config"
	"moo/internal/pipeline"
	"moo/internal/platform"
	"moo/internal/source"
)

func TestInstalledNameMatch0685(t *testing.T) {
	inst := map[string]bool{"Gitea": true, "1Panel": true}
	cases := []struct {
		name string
		want bool
	}{
		{"", false},
		{"Gitea", true},
		{"gitea", true},
		{"GITEA", true},
		{"1panel", true},
		{"other", false},
	}
	for _, c := range cases {
		if got := installedNameMatch(inst, c.name); got != c.want {
			t.Errorf("installedNameMatch(%q)=%v want %v", c.name, got, c.want)
		}
	}
	if installedNameMatch(nil, "gitea") {
		t.Error("nil map 不应命中")
	}
}

func TestListDownloadsInstalledCaseInsensitive0685(t *testing.T) {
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

	dir := t.TempDir()
	// gitea.fpk：文件名派生 appname 命中；wrapper.fpk：包内 manifest appname 命中（第二分支）；
	// other.fpk：未安装对照。
	writeTestFpk(t, filepath.Join(dir, "gitea.fpk"), "appname=gitea\nversion=1.0.0\n")
	writeTestFpk(t, filepath.Join(dir, "wrapper.fpk"), "appname=GITEA\nversion=1.0.1\n")
	writeTestFpk(t, filepath.Join(dir, "other.fpk"), "appname=other\nversion=1.0.2\n")
	names := []string{"gitea.fpk", "wrapper.fpk", "other.fpk"}
	// 压制 EnsureIndex 对真实 /vol1/1000/fpk 的后台全量扫描；并同步解析绕开竞态。
	fpkLocalInstance.SetExtraDirs([]string{dir})
	fpkLocalInstance.mu.Lock()
	fpkLocalInstance.listedAt = time.Now()
	fpkLocalInstance.scanFor = fpkLocalInstance.listedAt
	fpkLocalInstance.files = nil
	fpkLocalInstance.mu.Unlock()
	for _, n := range names {
		fpkLocalInstance.NotePath(filepath.Join(dir, n))
	}
	t.Cleanup(func() {
		fpkLocalInstance.mu.Lock()
		for _, n := range names {
			delete(fpkLocalInstance.byPath, filepath.Join(dir, n))
		}
		for _, k := range []string{"gitea", "other"} {
			delete(fpkLocalInstance.index, k)
			delete(fpkLocalInstance.cache, k)
		}
		fpkLocalInstance.mu.Unlock()
		fpkLocalInstance.SetExtraDirs(nil)
	})

	cfg := config.Default()
	s := &Server{Cfg: cfg, Src: source.NewManager(cfg), Pipe: &pipeline.Pipeline{Downloads: dir}}
	rec := httptest.NewRecorder()
	s.listDownloads(rec, httptest.NewRequest(http.MethodGet, "/api/fpk-downloads", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Files []map[string]any
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	got := map[string]map[string]any{}
	for _, f := range resp.Files {
		if n, _ := f["name"].(string); n != "" {
			got[n] = f
		}
	}
	for _, c := range []struct {
		name string
		want bool
	}{
		{"gitea.fpk", true},
		{"wrapper.fpk", true},
		{"other.fpk", false},
	} {
		f, ok := got[c.name]
		if !ok {
			t.Fatalf("响应缺少 %s: %+v", c.name, resp.Files)
		}
		inst, _ := f["installed"].(bool)
		if inst != c.want {
			t.Errorf("%s installed=%v want %v (appname=%v)", c.name, inst, c.want, f["appname"])
		}
	}
}
