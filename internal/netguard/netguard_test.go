package netguard

import (
	"strings"
	"testing"
)

func TestPublicRejectsInternal(t *testing.T) {
	SetTrustedOrigins(nil)
	cases := []string{
		"http://127.0.0.1:5666/",         // 环回
		"http://172.16.0.5/admin",        // 私网
		"http://172.16.0.1/",             // 私网
		"http://172.16.0.10/",            // 私网
		"http://169.254.169.254/latest/", // 链路本地/元数据
		"http://[::1]/",                  // IPv6 环回
		"http://localhost/x",             // 环回别名
		"ftp://github.com/a/b",           // 非 http(s)
		"--exec=whoami",                  // aria2 选项注入形态
		"file:///etc/passwd",             // 文件协议
		"http:///path",                   // 缺主机
	}
	for _, u := range cases {
		if _, err := Public(u); err == nil {
			t.Errorf("Public(%q) 应拒绝", u)
		}
	}
}

func TestPublicAllowsPublic(t *testing.T) {
	SetTrustedOrigins(nil)
	if _, err := Public("https://raw.githubusercontent.com/o/r/main/f.txt"); err != nil {
		t.Fatalf("公共 raw 地址应放行: %v", err)
	}
	if _, err := Public("https://cdn.jsdelivr.net/gh/o/r@main/f"); err != nil {
		t.Fatalf("公共 CDN 地址应放行: %v", err)
	}
}

func TestTrustedOriginAllowsExactPrivate(t *testing.T) {
	SetTrustedOrigins(func() []Origin {
		return []Origin{{Scheme: "http", Host: "172.16.0.99", Port: "8080"}}
	})
	defer SetTrustedOrigins(nil)
	// 精确 Origin（scheme+host+port）在 PublicTrusted 下放行（自建镜像/源场景）
	if _, err := PublicTrusted("http://172.16.0.99:8080/x"); err != nil {
		t.Fatalf("可信精确 origin 应放行: %v", err)
	}
	// 同主机其它端口 / 其它协议 / 严格 Public 一律拒绝（旧 host 级豁免已拆除）
	for _, u := range []string{
		"http://172.16.0.99:8081/x",
		"https://172.16.0.99:8080/x",
	} {
		if _, err := PublicTrusted(u); err == nil {
			t.Errorf("PublicTrusted(%q) 应拒绝（非精确 origin）", u)
		}
	}
	if _, err := Public("http://172.16.0.99:8080/x"); err == nil {
		t.Error("Public 必须严格拒绝私有地址（不继承可信 origin）")
	}
	if _, err := PublicTrusted("http://172.16.0.2/admin"); err == nil {
		t.Fatal("未登记私网地址应拒绝")
	}
}

func TestIsLoopback(t *testing.T) {
	ok := []string{"127.0.0.1", "127.5.6.7", "localhost", "::1", "LOCALHOST"}
	for _, h := range ok {
		if !IsLoopback(h) {
			t.Errorf("IsLoopback(%q) 应为 true", h)
		}
	}
	bad := []string{"172.16.0.1", "8.8.8.8", "example.com", ""}
	for _, h := range bad {
		if IsLoopback(h) {
			t.Errorf("IsLoopback(%q) 应为 false", h)
		}
	}
}

func TestPublicSchemeGuard(t *testing.T) {
	SetTrustedOrigins(nil)
	for _, u := range []string{
		"-x16",
		"--exec=touch /tmp/pwned",
		"javascript:alert(1)",
	} {
		if _, err := Public(u); err == nil {
			t.Errorf("Public(%q) 应拒绝（aria2/协议注入形态）", u)
		}
	}
	// 正常 URL 不因 guard 误伤（解析层）
	if h, err := Public("http://github.com/o/r"); err != nil || !strings.Contains(h, "github.com") {
		t.Errorf("正常 URL 应通过且返回主机, got %q %v", h, err)
	}
}
