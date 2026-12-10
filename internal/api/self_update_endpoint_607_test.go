package api

// 0.6.607：自更新发布端点可被 config 覆盖（内网 Gitea 演练）。
// 覆盖只改「去哪儿探测/下载」，验签链路不变（内嵌公钥 + .sha256 fail-closed）。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"moo/internal/config"
)

func TestSelfUpdateEndpointOverride(t *testing.T) {
	s := &Server{}
	if ep := s.selfUpdateEndpoint(); ep.apiBase != "https://api.github.com" || ep.webBase != "https://github.com" || ep.repo != "Blue-Mink/moo" {
		t.Fatalf("默认端点错误: %+v", ep)
	}
	s.setCfg(&config.Config{SelfUpdateBase: "http://192.0.2.10:3033/", SelfUpdateRepo: "bluemink/moo"})
	ep := s.selfUpdateEndpoint()
	if ep.webBase != "http://192.0.2.10:3033" || ep.apiBase != "http://192.0.2.10:3033/api/v1" || ep.repo != "bluemink/moo" {
		t.Fatalf("覆盖端点错误: %+v", ep)
	}
	u, name := s.selfUpdateFallbackAsset("0.6.608")
	if want := "http://192.0.2.10:3033/bluemink/moo/releases/download/v0.6.608/moo_0.6.608_x86.fpk"; u != want {
		t.Fatalf("兜底资产 URL=%s want=%s", u, want)
	}
	if name != "moo_0.6.608_x86.fpk" {
		t.Fatalf("兜底资产名=%s", name)
	}
}

func TestDoProbeUsesConfiguredSource(t *testing.T) {
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/bluemink/moo/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" {
			t.Fatal("空路径")
		}
		base := srvURL + "/bluemink/moo/releases/download/v0.6.608/moo_0.6.608_x86.fpk"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.6.608",
			"body":     "内网演练",
			"assets": []map[string]string{
				{"name": "moo_0.6.608_x86.fpk", "browser_download_url": base},
				{"name": "moo_0.6.608_x86.fpk.sha256", "browser_download_url": base + ".sha256"},
				{"name": "moo_0.6.608_x86.fpk.minisig", "browser_download_url": base + ".minisig"},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	s := &Server{Cfg: &config.Config{SelfUpdateBase: srv.URL, SelfUpdateRepo: "bluemink/moo"}}
	tag, assetURL, asset, shaURL, msURL, body, _, err := s.doProbe()
	if err != nil {
		t.Fatalf("doProbe err=%v", err)
	}
	if tag != "0.6.608" || asset != "moo_0.6.608_x86.fpk" || body != "内网演练" {
		t.Fatalf("tag=%s asset=%s body=%s", tag, asset, body)
	}
	if assetURL != srv.URL+"/bluemink/moo/releases/download/v0.6.608/moo_0.6.608_x86.fpk" {
		t.Fatalf("assetURL=%s", assetURL)
	}
	if shaURL == "" || msURL == "" {
		t.Fatalf("侧车缺失 sha=%q minisig=%q", shaURL, msURL)
	}
}
