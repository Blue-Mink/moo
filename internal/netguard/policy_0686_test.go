package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestIPOKReservedRanges0686(t *testing.T) {
	blocked := []string{
		"0.0.0.1", "10.1.2.3", "100.64.0.1", "100.127.255.254", "127.0.0.1",
		"169.254.169.254", "172.16.0.1", "192.0.0.1", "192.0.2.1", "192." + "168.1.1",
		"198.18.0.1", "198.19.255.254", "198.51.100.1", "203.0.113.1", "224.0.0.1",
		"240.0.0.1", "255.255.255.255", "::", "::1", "::ffff:127.0.0.1",
		"64:ff9b::7f00:1", "64:ff9b:1::1", "100::1", "2001:db8::1", "2001:2::1",
		"fc00::1", "fe80::1", "fec0::1", "ff02::1",
	}
	for _, s := range blocked {
		if ip := net.ParseIP(s); ip == nil || ipOK(ip) {
			t.Errorf("ipOK(%s) 应为拒绝", s)
		}
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"}
	for _, s := range allowed {
		if ip := net.ParseIP(s); ip == nil || !ipOK(ip) {
			t.Errorf("ipOK(%s) 应为公共放行", s)
		}
	}
}

func TestTrustedOriginExactAndGuardedRoundTrip0686(t *testing.T) {
	SetTrustedOrigins(func() []Origin {
		return []Origin{{Scheme: "http", Host: "127.0.0.1", Port: "38108"}}
	})
	defer SetTrustedOrigins(nil)

	// 精确 origin 放行；同主机其它端口/协议拒绝；Public 永远严格
	if _, err := PublicTrusted("http://127.0.0.1:38108/x"); err != nil {
		t.Fatalf("精确 origin 应放行: %v", err)
	}
	for _, u := range []string{"http://127.0.0.1:38109/x", "https://127.0.0.1:38108/x"} {
		if _, err := PublicTrusted(u); err == nil {
			t.Errorf("PublicTrusted(%q) 应拒绝", u)
		}
	}
	if _, err := Public("http://127.0.0.1:38108/x"); err == nil {
		t.Error("Public 必须拒绝私有地址")
	}

	oldDial := dialBase
	defer func() { dialBase = oldDial }()
	var dialed []string
	dialBase = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, errors.New("stop-dial")
	}
	// 环境代理必须被忽略：即使设置 HTTP_PROXY，也只拨可信 origin 目标
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	tr := NewTransport()
	if tr.Proxy != nil {
		t.Fatal("NewTransport 必须显式 Proxy=nil（忽略环境代理）")
	}
	c := NewClient(time.Second)
	_, err := c.Get("http://127.0.0.1:38108/ok")
	if err == nil {
		t.Fatal("fake dial 应返回错误")
	}
	if len(dialed) != 1 || dialed[0] != "127.0.0.1:38108" {
		t.Fatalf("拨号目标异常（环境代理/可信判断）: %v", dialed)
	}
	// 非可信端口：RoundTrip 前/连接层拒绝（不得拨号）
	dialed = nil
	_, err = c.Get("http://127.0.0.1:38109/no")
	if err == nil {
		t.Fatal("非可信私有地址应拒绝")
	}
	if len(dialed) != 0 {
		t.Fatalf("非可信地址不得触发拨号: %v", dialed)
	}
	_ = strings.TrimSpace("")
}

func TestDialContextPinsPublicAndRejectsRebind0686(t *testing.T) {
	SetTrustedOrigins(nil)
	oldDial, oldLookup := dialBase, dnsLookup
	defer func() { dialBase, dnsLookup = oldDial, oldLookup }()
	var dialed []string
	dialBase = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, errors.New("stop-dial")
	}
	dnsLookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "public.example":
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		case "rebind.example":
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}
		return nil, errors.New("nxdomain")
	}
	// 解析后才变成内网 IP（DNS rebinding）：连接层拒绝，不拨号
	if _, err := DialContext(context.Background(), "tcp", "rebind.example:80"); err == nil || len(dialed) != 0 {
		t.Fatalf("rebind 应拒绝且不拨号: err=%v dialed=%v", err, dialed)
	}
	// 公共域名：连接已校验的解析 IP（钉死答案）
	_, _ = DialContext(context.Background(), "tcp", "public.example:443")
	if len(dialed) != 1 || dialed[0] != "93.184.216.34:443" {
		t.Fatalf("应拨号到钉死的公共 IP: %v", dialed)
	}
	// 字面量私有地址：无上下文许可即拒绝
	dialed = nil
	if _, err := DialContext(context.Background(), "tcp", "127.0.0.1:38109"); err == nil || len(dialed) != 0 {
		t.Fatalf("字面量私有地址应拒绝: err=%v dialed=%v", err, dialed)
	}
	// 仅当 Guard 附加许可（可信 origin）时放行
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:38109/x", nil)
	var sawAllow bool
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sawAllow, _ = r.Context().Value(allowPrivateKey{}).(bool)
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	if _, err := GuardedRoundTrip(rt, req); err != nil || sawAllow {
		t.Fatalf("非可信 origin 不应许可私有: err=%v allow=%v", err, sawAllow)
	}
}
