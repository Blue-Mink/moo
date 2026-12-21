package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"moo/internal/config"
)

func TestImageMimeFromBytes0686(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	htmlWithSvg := []byte(`<?xml version="1.0"?><html><body><svg></svg></body></html>`)
	cases := []struct {
		name string
		body []byte
		want string
		ok   bool
	}{
		{"png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a}, "image/png", true},
		{"jpeg", []byte{0xff, 0xd8, 0xff, 0xe0}, "image/jpeg", true},
		{"gif", []byte("GIF89a"), "image/gif", true},
		{"webp", []byte("RIFF\x00\x00\x00\x00WEBP"), "image/webp", true},
		{"bmp", []byte("BM...."), "image/bmp", true},
		{"ico", []byte{0, 0, 1, 0, 1, 0}, "image/x-icon", true},
		{"svg", svg, "image/svg+xml", true},
		{"html-svg", htmlWithSvg, "", false},
		{"html", []byte("<!DOCTYPE html><html><script>alert(1)</script></html>"), "", false},
		{"text", []byte("<svg-ish plain text"), "", false},
		{"xmlnonimg", []byte(`<?xml version="1.0"?><data/>`), "", false},
	}
	for _, c := range cases {
		got, ok := imageMimeFromBytes(c.body)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got (%q,%v) want (%q,%v)", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestAssetResponsesForceSafeMime0686(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	html := []byte(`<!DOCTYPE html><html><script>alert(1)</script></html>`)

	// preview：上游声称 text/html 但内容是 SVG → 派生 SVG + sandbox CSP
	rec := httptest.NewRecorder()
	servePreview(rec, svg, "text/html")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("preview svg: code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("preview 缺 nosniff")
	}
	if !hasHeaderValue(rec.Header(), "Content-Security-Policy", "sandbox") {
		t.Errorf("preview SVG 缺 sandbox CSP: %v", rec.Header().Values("Content-Security-Policy"))
	}
	// preview：HTML 内容即使声明 image/png 也拒绝
	rec = httptest.NewRecorder()
	servePreview(rec, html, "image/png")
	if rec.Code != http.StatusUnsupportedMediaType || strings.Contains(rec.Body.String(), "<script") {
		t.Fatalf("preview html 应拒绝: code=%d body=%q", rec.Code, rec.Body.String())
	}
	// icon：application/xhtml+xml 不再可用
	rec = httptest.NewRecorder()
	writeIcon(rec, html, "application/xhtml+xml")
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("icon html 应拒绝: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	writeIcon(rec, svg, "application/xhtml+xml")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" ||
		!hasHeaderValue(rec.Header(), "Content-Security-Policy", "sandbox") {
		t.Fatalf("icon svg 头异常: %d %v", rec.Code, rec.Header())
	}
	// README：不管上游/缓存 ct 是什么一律 text/markdown + nosniff
	rec = httptest.NewRecorder()
	serveReadme(rec, httptest.NewRequest("GET", "/x", nil), []byte("# hi"), "text/html", "", false)
	if rec.Header().Get("Content-Type") != "text/markdown; charset=utf-8" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("README 响应头异常: %v", rec.Header())
	}
	if normalizeReadmeCT("text/html") != "text/markdown; charset=utf-8" {
		t.Fatal("normalizeReadmeCT 必须归一")
	}
}

func hasHeaderValue(h http.Header, key, substr string) bool {
	for _, v := range h.Values(key) {
		if strings.Contains(v, substr) {
			return true
		}
	}
	return false
}

func TestSecurityHeadersMiddleware0686(t *testing.T) {
	h := (&Server{}).withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/version", nil))
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"X-Frame-Options":         "SAMEORIGIN",
		"Content-Security-Policy": "frame-ancestors 'self'",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q want %q", k, got, v)
		}
	}
}

func TestBackupRedactsCredentialURLs0686(t *testing.T) {
	live := &config.Config{
		ProxyURL: "http://alice:s3cr3t@127.0.0.1:7890/path?token=abc",
		Sources:  []config.SourceRef{{URL: "https://bob:pw@example.com/src?access_token=zzz"}},
	}
	s := &Server{Cfg: live}
	snap := s.maskedConfigForBackup()
	for _, leak := range []string{"s3cr3t", "alice", "token=abc", "bob", "pw@", "zzz"} {
		b := snap.ProxyURL + " " + snap.Sources[0].URL
		if strings.Contains(b, leak) {
			t.Errorf("备份泄漏 %q: proxy=%q src=%q", leak, snap.ProxyURL, snap.Sources[0].URL)
		}
	}
	if live.ProxyURL == snap.ProxyURL || live.Sources[0].URL == snap.Sources[0].URL {
		t.Fatal("live 配置不应被备份脱敏改写")
	}
}
