package netx

import (
	"net/url"
	"strings"
	"testing"
)

func TestValidateRejectsUserinfo0686(t *testing.T) {
	bad := []string{
		"http://user:pass@127.0.0.1:7890",
		"https://u@proxy.example:8443",
		"socks5://user:pass@127.0.0.1:1080",
		"socks5h://user:pass@proxy.example:1080",
	}
	for _, u := range bad {
		if err := Validate(u); err == nil {
			t.Errorf("Validate(%q) 应拒绝内嵌凭据", u)
		}
		if d, err := Test(u, 0); err == nil || d != 0 {
			t.Errorf("Test(%q) 应直接拒绝: d=%v err=%v", u, d, err)
		}
	}
	if err := Validate("http://127.0.0.1:7890"); err != nil {
		t.Fatalf("无凭据代理应合法: %v", err)
	}
	// SetProxy 纵深防御：非法值不生效
	SetProxy("http://user:pass@127.0.0.1:7890")
	if got := ProxyURL(); got != "" {
		t.Fatalf("SetProxy 不应接受带凭据 URL: %q", got)
	}
}

func TestRedactURL0686(t *testing.T) {
	raw := "http://alice:s3cr3t@127.0.0.1:7890/path?token=abc&page=2#frag"
	got := RedactURL(raw)
	if strings.Contains(got, "alice") || strings.Contains(got, "s3cr3t") || strings.Contains(got, "abc") {
		t.Fatalf("凭据/敏感 query 未脱敏: %q", got)
	}
	if !strings.HasPrefix(got, "http://127.0.0.1:7890/path?") || !strings.Contains(got, "page=2") {
		t.Fatalf("脱敏后应保留主机/路径/普通参数: %q", got)
	}
	u, err := url.Parse(got)
	if err != nil || u.User != nil || u.Query().Get("token") != "***" || u.Query().Get("page") != "2" {
		t.Fatalf("脱敏结果异常: %q err=%v", got, err)
	}
	// 普通 URL 原样（幂等、不破坏日志可读性）
	for _, same := range []string{"https://raw.githubusercontent.com/a/b/main/README.md", "http://127.0.0.1:38108/moo/mate.json?page=1"} {
		if got := RedactURL(same); got != same {
			t.Errorf("普通 URL 不应改写: %q -> %q", same, got)
		}
	}
	// 常见签名参数掩码
	sig := RedactURL("https://example.com/a?X-Amz-Signature=deadbeef&X-Amz-Expires=60")
	if strings.Contains(sig, "deadbeef") || !strings.Contains(sig, "X-Amz-Expires=60") {
		t.Errorf("签名参数脱敏异常: %q", sig)
	}
	if got := RedactURL(""); got != "" {
		t.Errorf("空串应返回空: %q", got)
	}
	if got := RedactURL("http://[::1"); strings.Contains(got, "::1") {
		t.Errorf("无法解析 URL 不应原样回显: %q", got)
	}
}

func TestRedactText0686(t *testing.T) {
	msg := `Get "http://alice:s3cr3t@127.0.0.1:8080/x?token=abc": dial tcp: 失败`
	got := RedactText(msg)
	for _, leak := range []string{"alice", "s3cr3t", "abc"} {
		if strings.Contains(got, leak) {
			t.Errorf("RedactText 泄漏 %q: %q", leak, got)
		}
	}
	if !strings.Contains(got, "127.0.0.1:8080/x") || !strings.Contains(got, "dial tcp: 失败") {
		t.Errorf("RedactText 破坏可读部分: %q", got)
	}
	if plain := "普通日志 没有链接"; RedactText(plain) != plain {
		t.Errorf("普通文本不应改写: %q", RedactText(plain))
	}
}
