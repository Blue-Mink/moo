package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"moo/internal/config"
)

func TestCSPReportOnly0686(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest("GET", "/", nil)
	h := s.withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	got := rec.Header().Get("Content-Security-Policy-Report-Only")
	if got != s.cspPolicy(req) {
		t.Fatalf("Report-Only CSP 应为 cspPolicy 输出:\n got=%q\nwant=%q", got, s.cspPolicy(req))
	}
	for _, want := range []string{
		"default-src 'self'", "object-src 'none'", "frame-ancestors 'self'",
		"script-src 'self'", "style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob: https: http:", "connect-src 'self'", "frame-src 'self'",
		"report-uri /api/csp-report",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Report-Only CSP 缺少 %q", want)
		}
	}
	if strings.Contains(got, "frame-src *") || strings.Contains(got, "frame-src 'self' *") {
		t.Errorf("frame-src 不得含通配符: %q", got)
	}
	// 强制头仍保持最小设置（不因新增 Report-Only 改变）
	if enc := rec.Header().Get("Content-Security-Policy"); enc != "frame-ancestors 'self'" {
		t.Errorf("强制 CSP 应为最小 frame-ancestors，实际 %q", enc)
	}
	// 内联脚本哈希必须与仓库源 index.html 一致（构建产物原样复制）；支持多个内联块
	re := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	for _, p := range []string{"../../frontend/index.html", "../../web/dist/index.html"} {
		raw, err := os.ReadFile(p)
		if err != nil {
			if strings.Contains(p, "web/dist") {
				continue // 未构建时不强求
			}
			t.Fatalf("读 %s: %v", p, err)
		}
		found := 0
		for _, m := range re.FindAllSubmatch(raw, -1) {
			if strings.Contains(strings.ToLower(string(m[1])), "src=") {
				continue
			}
			if len(strings.TrimSpace(string(m[2]))) == 0 {
				continue
			}
			found++
			sum := sha256.Sum256(m[2])
			wantHash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
			if !strings.Contains(got, wantHash) {
				t.Errorf("%s 内联脚本哈希与 CSP 不一致: 需要 %s", p, wantHash)
			}
		}
		if found == 0 {
			t.Fatalf("%s 未找到内联启动脚本", p)
		}
	}
}

func TestL1LoopbackSensitiveReadsRequireGateway0686(t *testing.T) {
	t.Setenv("MOO_DATA", t.TempDir())
	s := &Server{Cfg: &config.Config{}}
	h := s.Handler(false)
	paths := []string{
		"/api/tasks",
		"/api/operations",
		"/api/operations/abc",
		"/api/operations/abc/events",
		"/api/installed-detail?appname=foo",
	}
	for _, p := range paths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("回环调试通道 GET %s 应为 403，实际 %d body=%s", p, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "history") || strings.Contains(rec.Body.String(), "operations") {
			t.Errorf("403 响应不应泄漏运行元数据: %s", rec.Body.String())
		}
	}
}

func TestL1OfficialStatusMinimalOnLoopback0686(t *testing.T) {
	_, mux := newSessionEncryptServer(t, true, sessionFixture())
	get := func(u *User) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/official/status", nil)
		if u != nil {
			req = req.WithContext(withUserCtx(req.Context(), *u))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status 应保持 200，实际 %d", rec.Code)
		}
		var st map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatalf("status JSON 解析失败: %v", err)
		}
		return st
	}
	anon := get(nil)
	if _, ok := anon["authorized"]; !ok || anon["can_admin"] != false {
		t.Fatalf("回环通道最小状态应含 authorized 且 can_admin=false: %v", anon)
	}
	for _, leak := range []string{"scopes", "expires_at", "session_encrypted", "encryption_available", "session_encryption_on", "encryption_mismatch", "panel_fallback", "scope_mode", "ui_supported", "pending", "last_error", "panel_base"} {
		if _, ok := anon[leak]; ok {
			t.Errorf("回环通道 status 不应暴露 %q: %v", leak, anon)
		}
	}
	// 面板网关管理员仍拿到完整字段（前端设置页依赖）
	adm := get(adminUser)
	if adm["can_admin"] != true {
		t.Fatalf("网关管理员 status 应 can_admin=true: %v", adm)
	}
	for _, k := range []string{"authorized", "session_encrypted", "encryption_available", "scope_mode"} {
		if _, ok := adm[k]; !ok {
			t.Errorf("网关管理员 status 缺少字段 %q", k)
		}
	}
}
