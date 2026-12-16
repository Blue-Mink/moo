package api

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"moo/internal/config"
	"moo/internal/pipeline"
	"moo/internal/platform"
	"moo/internal/source"
)

func TestParseAllowUserAuthorizationPathsBoundaries0681Blind(t *testing.T) {
	cases := []struct {
		query string
		want  *bool
		bad   bool
	}{
		{"", nil, false},
		{"?allow_user_authorization_paths=", nil, false},
		{"?allow_user_authorization_paths=%20%20", nil, false},
		{"?allow_user_authorization_paths=true", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=false", boolPtr0681(false), false},
		{"?allow_user_authorization_paths=TRUE", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=FALSE", boolPtr0681(false), false},
		{"?allow_user_authorization_paths=True", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=False", boolPtr0681(false), false},
		{"?allow_user_authorization_paths=%20true%20", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=true&allow_user_authorization_paths=false", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=true&other=1", boolPtr0681(true), false},
		{"?allow_user_authorization_paths=1", nil, true},
		{"?allow_user_authorization_paths=0", nil, true},
		{"?allow_user_authorization_paths=yes", nil, true},
		{"?allow_user_authorization_paths=no", nil, true},
		{"?allow_user_authorization_paths=t", nil, true},
		{"?allow_user_authorization_paths=f", nil, true},
		{"?allow_user_authorization_paths=truee", nil, true},
		{"?allow_user_authorization_paths=false1", nil, true},
		{"?allow_user_authorization_paths=on", nil, true},
		{"?allow_user_authorization_paths=%E7%9C%9F", nil, true},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/api/apps/x/install"+c.query, nil)
		got, err := parseAllowUserAuthorizationPaths(r)
		if c.bad {
			if err == nil {
				t.Errorf("query=%q 应报非法", c.query)
				continue
			}
			if !strings.Contains(err.Error(), "allow_user_authorization_paths") {
				t.Errorf("query=%q 错误文案应含参数名: %v", c.query, err)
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
			t.Errorf("query=%q 期望 %v 得到 %v", c.query, *c.want, got)
		}
	}
}

func TestAddScopeFieldsJSON0681Blind(t *testing.T) {
	m := addScopeFields(map[string]any{"ok": true}, nil, nil)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"api_scope":[]`) || !strings.Contains(s, `"old_api_scope":[]`) {
		t.Fatalf("空 scope 必须序列化为 [] 而非 null: %s", s)
	}
	if !strings.Contains(s, `"ok":true`) {
		t.Fatalf("既有字段丢失: %s", s)
	}
	m2 := addScopeFields(map[string]any{}, []string{" a ", "", "a", "b "}, []string{" c "})
	asc, _ := m2["api_scope"].([]string)
	if len(asc) != 3 || asc[0] != "a" || asc[1] != "a" || asc[2] != "b" {
		t.Fatalf("api_scope 规范化不符: %#v", m2["api_scope"])
	}
	old, _ := m2["old_api_scope"].([]string)
	if len(old) != 1 || old[0] != "c" {
		t.Fatalf("old_api_scope 规范化不符: %#v", m2["old_api_scope"])
	}
}

func scopeSourceServer0681(t *testing.T) *Server {
	t.Helper()
	t.Setenv("MOO_DATA", t.TempDir())
	cfg := config.Default()
	cfg.Sources = []config.SourceRef{{Name: "testsrc", URL: "http://127.0.0.1:1/index.json"}}
	m := source.NewManager(cfg)
	cache := `{"saved_at":"2026-01-01T00:00:00Z","sources":{"testsrc":{"updated_at":"2026-01-01T00:00:00Z","apps":{"demo":{"name":"demo","source":"testsrc","version":"1.0.0","download_url":"http://127.0.0.1:1/demo.fpk"}}}}}`
	p := filepath.Join(t.TempDir(), "cache.json")
	if err := os.WriteFile(p, []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := m.LoadCache(p); n != 1 {
		t.Fatalf("LoadCache 恢复源数=%d，期望 1", n)
	}
	return &Server{Cfg: cfg, Src: m, Pipe: &pipeline.Pipeline{}}
}

func TestAppInstallSSEInvalidAllow400BeforeStream0681Blind(t *testing.T) {
	s := scopeSourceServer0681(t)
	req := httptest.NewRequest("POST", "/api/apps/demo@testsrc/install?allow_user_authorization_paths=maybe", nil)
	req.SetPathValue("key", "demo@testsrc")
	rec := httptest.NewRecorder()
	s.appInstallSSE(rec, req)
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

func newScopeUpdateDaemon0681(t *testing.T) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/v1/app/installed", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"total":1,"list":[{"appName":"demo","name":"Demo","version":"0.9.0","status":"running"}]}}`)
	})
	mux.HandleFunc("/rpc/v1/update/info", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"wizardInfo":{"installedVolumeID":1}}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})
	lis, err := net.Listen("unix", t.TempDir()+"/scope-update.sock")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	platform.SetDaemonSocketForTest(lis.Addr().String())
}

func TestAppUpdateSSEInvalidAllow400BeforeStream0681Blind(t *testing.T) {
	newScopeUpdateDaemon0681(t)
	s := scopeSourceServer0681(t)
	req := httptest.NewRequest("POST", "/api/apps/demo@testsrc/update?allow_user_authorization_paths=1", nil)
	req.SetPathValue("key", "demo@testsrc")
	rec := httptest.NewRecorder()
	s.appUpdateSSE(rec, req)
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
