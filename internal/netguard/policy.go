package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const trustedTTL = 30 * time.Second

// Origin 是管理员显式配置的可信源（精确 scheme + host + port）。
// Port 为空表示任意端口，仅供测试注入（生产 SetupNetguard 始终写实际端口）。
type Origin struct {
	Scheme string
	Host   string
	Port   string
}

func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if i := strings.IndexByte(h, '%'); i >= 0 { // IPv6 zone：按裸地址处理
		h = h[:i]
	}
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	return strings.TrimSuffix(h, ".")
}

func portForScheme(scheme string) string {
	if scheme == "https" {
		return "443"
	}
	return "80"
}

func (o Origin) normalized() Origin {
	o.Scheme = strings.ToLower(strings.TrimSpace(o.Scheme))
	o.Host = normalizeHost(o.Host)
	o.Port = strings.TrimSpace(o.Port)
	return o
}

// ParseOrigin 从绝对 URL 提取规范化 origin（默认端口显式化）。
func ParseOrigin(raw string) (Origin, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Origin{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Origin{}, false
	}
	host := normalizeHost(u.Hostname())
	if host == "" {
		return Origin{}, false
	}
	port := u.Port()
	if port == "" {
		port = portForScheme(u.Scheme)
	}
	return Origin{Scheme: u.Scheme, Host: host, Port: port}, true
}

func (o Origin) matchURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if o.Scheme != "" && o.Scheme != scheme {
		return false
	}
	if normalizeHost(u.Hostname()) != o.Host {
		return false
	}
	port := u.Port()
	if port == "" {
		port = portForScheme(scheme)
	}
	return o.Port == "" || o.Port == port
}

func (o Origin) matchHostPort(host, port string) bool {
	if normalizeHost(host) != o.Host {
		return false
	}
	return o.Port == "" || o.Port == port
}

var (
	originMu       sync.Mutex
	originProvider func() []Origin
	trustedCache   []Origin
	trustedAt      time.Time
)

// SetTrustedOrigins 注册可信源重建器（30s TTL 刷新）；nil 表示清空。
func SetTrustedOrigins(f func() []Origin) {
	originMu.Lock()
	originProvider = f
	trustedCache = nil
	trustedAt = time.Time{}
	originMu.Unlock()
}

func trustedOrigins() []Origin {
	originMu.Lock()
	need := originProvider != nil && (trustedCache == nil || time.Since(trustedAt) > trustedTTL)
	fn := originProvider
	originMu.Unlock()
	if need && fn != nil {
		raw := fn()
		out := make([]Origin, 0, len(raw))
		for _, o := range raw {
			o = o.normalized()
			if o.Host == "" {
				continue
			}
			if o.Scheme != "" && o.Scheme != "http" && o.Scheme != "https" {
				continue
			}
			out = append(out, o)
		}
		originMu.Lock()
		trustedCache = out
		trustedAt = time.Now()
		originMu.Unlock()
	}
	originMu.Lock()
	defer originMu.Unlock()
	return trustedCache
}

func originTrustedURL(u *url.URL) bool {
	for _, o := range trustedOrigins() {
		if o.matchURL(u) {
			return true
		}
	}
	return false
}

type allowPrivateKey struct{}

// GuardedRoundTrip 为一次请求挂上「仅可信 Origin 允许私有地址」的上下文，
// 并限定 http/https；连接层由 DialContext 强制校验。
func GuardedRoundTrip(base http.RoundTripper, req *http.Request) (*http.Response, error) {
	if base == nil || req == nil || req.URL == nil {
		return nil, errors.New("无效请求")
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil, fmt.Errorf("禁止的协议 %q（仅 http/https）", req.URL.Scheme)
	}
	ctx := context.WithValue(req.Context(), allowPrivateKey{}, originTrustedURL(req.URL))
	return base.RoundTrip(req.WithContext(ctx))
}

// dialBase 可注入（单测用）；默认系统拨号器的 TCP 直连。
var dialBase = func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return d.DialContext(ctx, network, addr)
}

func splitHostZone(host string) (string, string) {
	if i := strings.IndexByte(host, '%'); i >= 0 {
		return host[:i], host[i:]
	}
	return host, ""
}

// DialContext 连接层校验：域名解析后全部地址须公共，否则拒绝；只连接已校验的
// 解析结果 IP（钉死答案，防 DNS rebinding）。可信 Origin 才允许私有地址。
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("地址不合法: %v", err)
	}
	allowPrivate, _ := ctx.Value(allowPrivateKey{}).(bool)
	hostPart, zone := splitHostZone(host)
	if ip := net.ParseIP(hostPart); ip != nil {
		if !allowPrivate && (!ipOK(ip) || zone != "") {
			return nil, fmt.Errorf("禁止连接内网/保留地址 %s", host)
		}
		return dialBase(ctx, network, net.JoinHostPort(hostPart, port))
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	addrs, err := dnsLookup(rctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("主机解析失败（拒绝连接）: %v", err)
	}
	var chosen net.IP
	for _, a := range addrs {
		if a.IP == nil {
			continue
		}
		if !allowPrivate && !ipOK(a.IP) {
			return nil, fmt.Errorf("主机 %s 解析到内网/保留地址 %s（拒绝连接）", host, a.IP)
		}
		if chosen == nil {
			chosen = a.IP
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("主机解析无可用地址: %s", host)
	}
	return dialBase(ctx, network, net.JoinHostPort(chosen.String(), port))
}

// NewTransport 返回显式禁用环境代理、连接层校验的 Transport。
func NewTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil, // 不读 HTTP_PROXY/HTTPS_PROXY：所有连接走校验后的 DialContext
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DialContext:           DialContext,
	}
}

type guardTransport struct{ base http.RoundTripper }

func (g guardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return GuardedRoundTrip(g.base, req)
}

// NewClient 返回带连接校验 + 逐跳严格重定向校验的 Client。
func NewClient(timeout time.Duration) *http.Client {
	c := &http.Client{Transport: guardTransport{base: NewTransport()}, CheckRedirect: CheckRedirect}
	if timeout > 0 {
		c.Timeout = timeout
	}
	return c
}

// CheckRedirect 逐跳校验重定向目标：只允许公共 http/https，可信 Origin 不继承。
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("重定向次数过多（超过 10 跳）")
	}
	return CheckURL(req.URL, false)
}
