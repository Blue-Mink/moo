package api

// 0.6.667（FnDepot#30）：已装但不在任何启用源里的「裸卡片」更新时，
// 不再报「应用不存在: X」，而是给可执行提示（去应用中心更新 / 补源）。
// 反向验证：去掉 store_ops.go 的裸卡片分支，本用例必须失败（404 + 误导文案）。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"moo/internal/config"
	"moo/internal/operation"
	"moo/internal/panel"
	"moo/internal/platform"
	"moo/internal/source"
)

func bareUpdateServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("MOO_DATA", t.TempDir())
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/v1/app/installed", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"total":1,"list":[{"appName":"Home-Assistant","name":"Home Assistant","version":"2024.1.0","status":"running"}]}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})
	lis, err := net.Listen("unix", t.TempDir()+"/bare-api.sock")
	if err != nil {
		t.Fatalf("起假 daemon 失败：%v", err)
	}
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	platform.SetDaemonSocketForTest(lis.Addr().String())

	cfg := config.Default()
	cfg.Sources = nil // 没有任何启用源：裸卡片形成条件
	return &Server{
		Cfg: cfg, Src: source.NewManager(cfg), Ops: operation.NewQueue(),
		Panel: &Panel{listApps: func(context.Context) ([]panel.PanelApp, error) {
			return nil, fmt.Errorf("测试：不查官方目录")
		}},
	}
}

func doBareUpdate(s *Server, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/apps/"+key+"/update", nil)
	req.SetPathValue("key", key)
	rec := httptest.NewRecorder()
	s.appUpdateSSE(rec, req)
	return rec
}

// TestAppUpdateBareInstalledNoSource 已装 + 无源条目 → 409 + 明确文案。
func TestAppUpdateBareInstalledNoSource(t *testing.T) {
	s := bareUpdateServer(t)
	rec := doBareUpdate(s, "Home-Assistant")
	if rec.Code != http.StatusConflict {
		t.Fatalf("应 409（应用已安装但无源入口），实际 %d：%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "应用不存在") {
		t.Fatalf("不得再出现「应用不存在」误导文案：%s", body)
	}
	for _, want := range []string{"已安装", "应用源", "应用中心"} {
		if !strings.Contains(body, want) {
			t.Fatalf("文案缺 %q：%s", want, body)
		}
	}
}

// TestAppUpdateUnknownStill404 未安装且无源 → 仍 404「应用不存在」（不误报已安装）。
func TestAppUpdateUnknownStill404(t *testing.T) {
	s := bareUpdateServer(t)
	rec := doBareUpdate(s, "No-Such-App")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未安装应 404，实际 %d：%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "应用不存在") {
		t.Fatalf("404 文案应为「应用不存在」：%s", rec.Body.String())
	}
}
