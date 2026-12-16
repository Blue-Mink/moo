package api

// 2026-12-14（TASK A / RV4）：目录重建必须补齐已装事实（installed_meta）。
// 反向验证：去掉 store_catalog.go 的 refreshInstalledFacts(...) 调用，本用例必须失败。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"moo/internal/attribution"
	"moo/internal/config"
	"moo/internal/operation"
	"moo/internal/panel"
	"moo/internal/platform"
	"moo/internal/source"
)

func installedFactsCatalogServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("MOO_DATA", t.TempDir())
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/v1/app/installed", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"total":1,"list":[{"appName":"new-api","name":"New API","version":"1.0.0-rc.37","status":"running"}]}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"code":0,"data":{}}`) })
	lis, err := net.Listen("unix", t.TempDir()+"/facts-api.sock")
	if err != nil {
		t.Fatalf("起假 daemon 失败：%v", err)
	}
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	platform.SetDaemonSocketForTest(lis.Addr().String())

	cfg := config.Default()
	cfg.Sources = nil
	return &Server{
		Cfg: cfg, Src: source.NewManager(cfg), Ops: operation.NewQueue(),
		InstalledMeta: attribution.NewInstalledMeta(""),
		Panel: &Panel{listApps: func(context.Context) ([]panel.PanelApp, error) {
			return nil, fmt.Errorf("测试：不查官方目录")
		}},
	}
}

// TestBuildCatalogRefreshesInstalledFacts 重建目录时补齐事实并命中；10 分钟内不重复读盘。
func TestBuildCatalogRefreshesInstalledFacts(t *testing.T) {
	s := installedFactsCatalogServer(t)
	varApps := filepath.Join(t.TempDir(), "var_apps")
	writeTestManifest(t, varApps, "new-api",
		"version = 1.0.0-rc.37\ndistributor = Blue-Mink\nmaintainer = QuantumNous\n")
	withManifestRoots(t, varApps)
	setInstalledFactsRefreshAtForTest(t, time.Time{})

	if out := s.buildCatalog("facts-1"); len(out) != 1 {
		t.Fatalf("目录条目数=%d want 1", len(out))
	}
	if f, ok := s.InstalledMeta.Get("new-api"); !ok || f.Distributor != "Blue-Mink" || f.Maintainer != "QuantumNous" {
		t.Fatalf("重建应补齐已装事实：%+v ok=%v", f, ok)
	}

	// 清事实 + 换作者：10 分钟窗口内再次重建不得重新读盘（事实应保持缺失）。
	s.InstalledMeta.Forget("new-api")
	writeTestManifest(t, varApps, "new-api",
		"version = 1.0.0-rc.37\ndistributor = Second-Co\nmaintainer = SecondMo\n")
	s.buildCatalog("facts-2")
	if f, ok := s.InstalledMeta.Get("new-api"); ok {
		t.Fatalf("10 分钟内不应重复刷新，却写入了 %+v", f)
	}

	// 越过节流窗口 → 必须重新刷新。
	setInstalledFactsRefreshAtForTest(t, time.Now().Add(-installedFactsRefreshInterval-time.Minute))
	s.buildCatalog("facts-3")
	if f, ok := s.InstalledMeta.Get("new-api"); !ok || f.Distributor != "Second-Co" {
		t.Fatalf("超过节流窗口应重新刷新：%+v ok=%v", f, ok)
	}
}
