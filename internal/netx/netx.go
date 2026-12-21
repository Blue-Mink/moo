// Package netx：「科学加速」出网代理（0.6.206，加速源设置末卡片）。
//
// 启用后仅把发往 GitHub 域名（github.com 及其子域：raw/codeload/object
// user-content、githubassets 等）的流量改道本机代理；国内镜像域名
// （gh-proxy 等）与其余流量继续直连——代理挂掉不会打断镜像加速，
// GitHub 直连候选走代理失败时由上层既有镜像回退链接管。
//
// 支持 http/https/socks4/socks5（如 socks5://127.0.0.1:1080）。
// 配置为进程级全局：SetProxy 后所有 netx 客户端即时生效，无需重建。
package netx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"moo/internal/netguard"
)

var (
	mu     sync.RWMutex
	proxyU string

	transMu sync.Mutex
	trans   = map[string]*http.Transport{}
)

// SetProxy 设置代理地址（"" = 关闭）。非法地址（含 userinfo 凭据）一律视为关闭。
func SetProxy(u string) {
	u = strings.TrimSpace(u)
	if u != "" && Validate(u) != nil {
		u = ""
	}
	mu.Lock()
	proxyU = u
	mu.Unlock()
}

// ProxyURL 返回当前生效的代理地址（"" = 关闭）。
func ProxyURL() string {
	mu.RLock()
	defer mu.RUnlock()
	return proxyU
}

// isGitHubHost 判断目标是否 GitHub 域名（仅这些走代理）。
func isGitHubHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host == "github.com" ||
		host == "github.dev" || // 裸域名（开发者门户 CNAME）
		host == "githubassets.com" || // 裸域名（资产 CDN 兜底）
		strings.HasSuffix(host, ".github.com") ||
		strings.HasSuffix(host, ".githubusercontent.com") ||
		strings.HasSuffix(host, ".github.dev") ||
		strings.HasSuffix(host, ".githubassets.com")
}

func directDialer() *net.Dialer {
	return &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
}

type proxyDialKey struct{}

func withProxyDial(ctx context.Context) context.Context {
	return context.WithValue(ctx, proxyDialKey{}, true)
}

func proxyDialAllowed(ctx context.Context) bool {
	v, _ := ctx.Value(proxyDialKey{}).(bool)
	return v
}

func proxyHostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// transportFor 取指定代理地址对应的 transport（每地址一份缓存，连接池复用）。
// 所有直连/重定向流量仍走 netguard 校验过的 DialContext；只有 GitHub 域名
// 且代理配置合法时才经管理员配置的代理，且显式忽略 HTTP_PROXY 环境变量。
// 地址非法（含 userinfo）时回退「无代理由 netguard 校验」的直连 transport。
func transportFor(u string) *http.Transport {
	u = strings.TrimSpace(u)
	transMu.Lock()
	defer transMu.Unlock()
	if t, ok := trans[u]; ok {
		return t
	}
	t := netguard.NewTransport()
	ok := false
	if u != "" && Validate(u) == nil {
		if pu, perr := url.Parse(u); perr == nil && pu.Host != "" {
			switch pu.Scheme {
			case "http", "https":
				paddr := proxyHostPort(pu)
				proxyURL := *pu
				t.Proxy = func(req *http.Request) (*url.URL, error) {
					if isGitHubHost(req.URL.Hostname()) {
						return &proxyURL, nil
					}
					return nil, nil
				}
				direct := directDialer()
				t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
					if addr == paddr && proxyDialAllowed(ctx) {
						return direct.DialContext(ctx, network, addr)
					}
					return netguard.DialContext(ctx, network, addr)
				}
				ok = true
			case "socks4", "socks5", "socks5h":
				dialer, derr := proxy.FromURL(pu, proxy.Direct)
				if derr == nil {
					t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
						host, _, serr := net.SplitHostPort(addr)
						if serr == nil && isGitHubHost(host) {
							return dialer.Dial(network, addr)
						}
						return netguard.DialContext(ctx, network, addr)
					}
					ok = true
				}
			}
		}
	}
	if !ok {
		t = netguard.NewTransport()
	}
	trans[u] = t
	return t
}

// dynamicTransport 请求时按当前（或指定）代理配置选 transport：
// 保存新代理后无需重建 client 即生效。
type dynamicTransport struct {
	proxy func() string
}

func (d dynamicTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := ProxyURL()
	if d.proxy != nil {
		u = d.proxy()
	}
	// 仅 GitHub 目标经 HTTP(S) 代理时才允许 DialContext 连到代理自身地址。
	if u != "" && isGitHubHost(req.URL.Hostname()) {
		if pu, err := url.Parse(u); err == nil && (pu.Scheme == "http" || pu.Scheme == "https") {
			req = req.WithContext(withProxyDial(req.Context()))
		}
	}
	return netguard.GuardedRoundTrip(transportFor(u), req)
}

// NewClient 返回带「科学加速」代理的 HTTP client（GitHub 域名走代理、
// 其余直连；代理配置变更即时生效）。timeout<=0 表示不设整体超时
// （由调用方 context 控制）。始终带 netguard 连接/重定向校验。
func NewClient(timeout time.Duration) *http.Client {
	c := &http.Client{Transport: dynamicTransport{}, CheckRedirect: netguard.CheckRedirect}
	if timeout > 0 {
		c.Timeout = timeout
	}
	return c
}

// Validate 校验代理地址（scheme 须为 http/https/socks4/socks5 且带 host；
// 不接受 URL 内嵌凭据 userinfo——会进日志/备份，认证代理需求另行设计）。
func Validate(u string) error {
	pu, err := url.Parse(strings.TrimSpace(u))
	if err != nil || pu.Host == "" {
		return errors.New("代理地址不合法")
	}
	if pu.User != nil {
		return errors.New("代理地址不允许内嵌账号密码（userinfo）；请移除后使用无凭据代理")
	}
	switch pu.Scheme {
	case "http", "https", "socks4", "socks5", "socks5h":
		return nil
	}
	return errors.New("仅支持 http/https/socks4/socks5/socks5h 代理")
}

// Test 经指定代理探测 https://github.com（HEAD，独立于当前保存的配置），
// 返回 (耗时, 错误)。
func Test(u string, timeout time.Duration) (time.Duration, error) {
	u = strings.TrimSpace(u)
	if err := Validate(u); err != nil {
		return 0, err
	}
	c := &http.Client{
		Timeout:       timeout,
		Transport:     dynamicTransport{proxy: func() string { return u }},
		CheckRedirect: netguard.CheckRedirect,
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodHead, "https://github.com", nil)
	if err != nil {
		return 0, err
	}
	t0 := time.Now()
	resp, err := c.Do(req)
	lat := time.Since(t0)
	if err != nil {
		return lat, err
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return lat, errors.New("github.com 返回 " + resp.Status)
	}
	return lat, nil
}
