package api

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"moo/internal/config"
)

func TestCSPFrameSourcesP1(t *testing.T) {
	s := &Server{}
	s.recordCSPFrameOrigin("https://panel.example.test:8443/oauth?x=1")
	for _, bad := range []string{"javascript:alert(1)", "https://u:p@evil.example/x", "not a url", ""} {
		s.recordCSPFrameOrigin(bad)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "nas.example.test:38100"
	pol := s.cspPolicy(req)
	for _, want := range []string{
		"frame-src 'self'", "https://panel.example.test:8443",
		"http://nas.example.test:5666", "https://nas.example.test:5667",
		"report-uri /api/csp-report",
	} {
		if !strings.Contains(pol, want) {
			t.Errorf("CSP 缺 %q: %s", want, pol)
		}
	}
	for _, leak := range []string{"evil.example", "u:p@", "javascript:alert"} {
		if strings.Contains(pol, leak) {
			t.Errorf("非法 origin 不应进 frame-src %q: %s", leak, pol)
		}
	}
	if strings.Contains(pol, "frame-src 'self' *") || strings.Contains(pol, " frame-src *") {
		t.Errorf("frame-src 不得通配: %s", pol)
	}
	// img-src 放行外部 README 图片方案源（https:/http:），但仍不得出现通配 *
	if !strings.Contains(pol, "img-src 'self' data: blob: https: http:") {
		t.Errorf("img-src 应放行外部图片方案源: %s", pol)
	}
	if strings.Contains(pol, "img-src *") || strings.Contains(pol, "img-src 'self' *") {
		t.Errorf("img-src 不得通配: %s", pol)
	}
	// 网关前缀 → report-uri 带 /app/moo 前缀
	gwReq := httptest.NewRequest(http.MethodGet, GatewayPrefix+"/apps/x", nil)
	if got := s.cspPolicy(gwReq); !strings.Contains(got, "report-uri "+GatewayPrefix+"/api/csp-report") {
		t.Errorf("网关前缀 report-uri 不符: %s", got)
	}
	// 配置 panel_base_url 进白名单；同主机默认面板端口仅非网关
	s2 := &Server{Cfg: &config.Config{PanelBaseURL: "https://panel.example.test:5666"}}
	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	req3.Host = "nas.example.test:38100"
	if got := s2.cspPolicy(req3); !strings.Contains(got, "https://panel.example.test:5666") {
		t.Errorf("配置 panel_base_url 未进 frame-src: %s", got)
	}
	// 有界 16
	for i := 0; i < 20; i++ {
		s.recordCSPFrameOrigin("https://p" + strconv.Itoa(i) + ".example.test")
	}
	if len(s.cspFrameExtra) > 16 {
		t.Fatalf("记录 origin 应 ≤16，实际 %d", len(s.cspFrameExtra))
	}
}

func TestCSPEnforceAndHashP1(t *testing.T) {
	t.Setenv("MOO_CSP_ENFORCE", "1")
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	s.withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Security-Policy"); got != s.cspPolicy(req) {
		t.Fatalf("强制模式应下发完整 CSP:\n got=%q\nwant=%q", got, s.cspPolicy(req))
	}
	if ro := rec.Header().Get("Content-Security-Policy-Report-Only"); ro != "" {
		t.Errorf("强制模式不应再带 Report-Only: %q", ro)
	}
	// 生成常量必须与 frontend/index.html 的内联脚本逐块一致
	raw, err := os.ReadFile("../../frontend/index.html")
	if err != nil {
		t.Fatalf("读 frontend/index.html: %v", err)
	}
	re := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	var exprs []string
	for _, m := range re.FindAllSubmatch(raw, -1) {
		if strings.Contains(strings.ToLower(string(m[1])), "src=") || len(strings.TrimSpace(string(m[2]))) == 0 {
			continue
		}
		sum := sha256.Sum256(m[2])
		e := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(strings.Join(exprs, " "), e) {
			exprs = append(exprs, e)
		}
	}
	if len(exprs) == 0 {
		t.Fatal("frontend/index.html 未找到内联脚本")
	}
	if strings.Join(exprs, " ") != cspInlineScriptHashes {
		t.Fatalf("生成哈希过期：运行 python3 tools/gen_csp_hash.py\n got=%s\nwant=%s", cspInlineScriptHashes, strings.Join(exprs, " "))
	}
}

func TestCSPEnforceConfigSwitchP1(t *testing.T) {
	// 无 env：由配置 csp_enforce 控制（主 NAS 原生应用无平台 env 注入入口）
	t.Setenv("MOO_CSP_ENFORCE", "")
	s := &Server{Cfg: &config.Config{CSPEnforce: true}}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	s.withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Security-Policy"); got != s.cspPolicy(req) {
		t.Fatalf("csp_enforce=true 应下加强制 CSP: %q", got)
	}
	if ro := rec.Header().Get("Content-Security-Policy-Report-Only"); ro != "" {
		t.Errorf("强制时不应带 Report-Only: %q", ro)
	}
	// env=0 显式优先于配置 → 回退 Report-Only
	t.Setenv("MOO_CSP_ENFORCE", "0")
	rec2 := httptest.NewRecorder()
	s.withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(rec2, req)
	if rec2.Header().Get("Content-Security-Policy-Report-Only") != s.cspPolicy(req) {
		t.Errorf("MOO_CSP_ENFORCE=0 应压过 csp_enforce=true，回退 Report-Only 完整策略")
	}
	if rec2.Header().Get("Content-Security-Policy") != "frame-ancestors 'self'" {
		t.Errorf("回退模式 CSP 基础头应为 frame-ancestors 'self': %q", rec2.Header().Get("Content-Security-Policy"))
	}
	// 默认（无 env、配置 false）仍是 Report-Only
	t.Setenv("MOO_CSP_ENFORCE", "")
	s2 := &Server{Cfg: &config.Config{}}
	rec3 := httptest.NewRecorder()
	s2.withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(rec3, req)
	if rec3.Header().Get("Content-Security-Policy-Report-Only") != s2.cspPolicy(req) {
		t.Errorf("默认应为 Report-Only 完整策略")
	}
}
