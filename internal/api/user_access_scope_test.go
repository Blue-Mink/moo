package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"moo/internal/config"
	"moo/internal/pipeline"
	"moo/internal/source"
)

func TestParseAllowUserAuthorizationPaths0681(t *testing.T) {
	cases := []struct {
		query string
		want  *bool
		bad   bool
	}{
		{"", nil, false},
		{"?allow_user_authorization_paths=", nil, false},
		{"?allow_user_authorization_paths=true", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=false", boolPtr0681(false), false},
		{"?allow_user_authorization_paths=TRUE", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=1", nil, true},
		{"?allow_user_authorization_paths=yes", nil, true},
		{"?allow_user_authorization_paths=maybe", nil, true},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/api/apps/x/install"+c.query, nil)
		got, err := parseAllowUserAuthorizationPaths(r)
		if c.bad {
			if err == nil {
				t.Errorf("query=%q 应报非法", c.query)
			}
			continue
		}
		if err != nil {
			t.Errorf("query=%q 意外错误: %v", c.query, err)
			continue
		}
		if c.want == nil {
			if got != nil {
				t.Errorf("query=%q 期望 nil 得到 %v", c.query, *got)
			}
			continue
		}
		if got == nil || *got != *c.want {
			t.Errorf("query=%q 值不符: %v", c.query, got)
		}
	}
}

func boolPtr0681(v bool) *bool { return &v }

func TestAddScopeFields0681(t *testing.T) {
	got := addScopeFields(map[string]any{"x": 1}, nil, []string{" trim.app.center "})
	asc, ok := got["api_scope"].([]string)
	if !ok || asc == nil || len(asc) != 0 {
		t.Fatalf("api_scope 应为非 nil 空数组: %#v", got["api_scope"])
	}
	old, ok := got["old_api_scope"].([]string)
	if !ok || len(old) != 1 || old[0] != "trim.app.center" {
		t.Fatalf("old_api_scope = %#v", got["old_api_scope"])
	}
}

func TestPanelInstallSSEInvalidAllowParam400BeforeStream0681(t *testing.T) {
	cfg := &config.Config{}
	s := &Server{Cfg: cfg, Src: source.NewManager(cfg), Pipe: &pipeline.Pipeline{}}
	req := httptest.NewRequest("POST", "/api/apps/demo/install?allow_user_authorization_paths=maybe", nil)
	req.SetPathValue("key", "demo")
	rec := httptest.NewRecorder()
	s.panelInstallSSE(rec, req, "install")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 allow 参数应在 SSE 启动前 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("应返回 JSON 错误而非 SSE，Content-Type=%q body=%s", ct, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") == "no-cache" {
		t.Fatalf("不应已启动 SSE 响应头: %v", rec.Header())
	}
}

func TestFpkDownloadWizardReturnsAPIScope0681(t *testing.T) {
	dir := t.TempDir()
	name := "demo_1.0.0_x86.fpk"
	writeTestFpkEntries(t, filepath.Join(dir, name), map[string]string{
		"manifest":        "appname = demo\nversion = 1.0.0\n",
		"wizard/install":  `[{"stepTitle":"安装"}]`,
		"config/resource": `{"api-scope":["trim.file.userAccess","trim.app.center"]}`,
	})
	s := &Server{Pipe: &pipeline.Pipeline{Downloads: dir}}
	call := func(n string) map[string]any {
		req := httptest.NewRequest("GET", "/api/fpk-downloads/"+n+"/wizard", nil)
		req.SetPathValue("name", n)
		rec := httptest.NewRecorder()
		s.fpkDownloadWizard(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("wizard %s 期望 200 得到 %d: %s", n, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("解析响应失败: %v (%s)", err, rec.Body.String())
		}
		return out
	}
	out := call(name)
	asc, ok := out["api_scope"].([]any)
	if !ok || len(asc) != 2 || asc[0] != platformUserAccessScopeTestConst || asc[1] != "trim.app.center" {
		t.Fatalf("api_scope = %#v", out["api_scope"])
	}
	if old, ok := out["old_api_scope"].([]any); !ok || len(old) != 0 {
		t.Fatalf("old_api_scope 应为空数组: %#v", out["old_api_scope"])
	}
	if out["has_wizard"] != true {
		t.Fatalf("has_wizard = %v", out["has_wizard"])
	}

	// 旧包无 config/resource → api_scope 为空数组（字段仍存在）
	name2 := "old_1.0.0_x86.fpk"
	writeTestFpkEntries(t, filepath.Join(dir, name2), map[string]string{
		"manifest": "appname = old\nversion = 1.0.0\n",
	})
	out2 := call(name2)
	if asc2, ok := out2["api_scope"].([]any); !ok || len(asc2) != 0 {
		t.Fatalf("旧包 api_scope 应为空数组: %#v", out2["api_scope"])
	}
	if _, ok := out2["old_api_scope"]; !ok {
		t.Fatal("旧包也应有 old_api_scope 字段")
	}
}

const platformUserAccessScopeTestConst = "trim.file.userAccess"
