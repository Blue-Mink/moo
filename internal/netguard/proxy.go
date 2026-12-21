// EgressProxy：Moo 进程内的本机回环受保护出站代理，供 aria2 恢复多连接下载。
//
// 安全模型（0.6.686 后续批次）：
//   - aria2 自身解析 DNS 并跟随重定向，无法复用 Go 的 DialContext/CheckRedirect，
//     因此不让它直连：aria2 的 --all-proxy 指向本代理（127.0.0.1 随机端口 +
//     随机 Basic 代理口令），由本代理在每次请求/CONNECT 上执行 netguard 校验；
//   - 普通 HTTP 请求经受保护 Transport（GuardedRoundTrip + DialContext），每次
//     重新解析并钉死已验证 IP；CONNECT 在拨号前做同样的连接层校验；
//   - 代理不跟随重定向：3xx 原样回给 aria2，下一跳仍走本代理重新校验；
//   - 仅允许 GET/HEAD/CONNECT，拒绝带 userinfo 的目标 URL，剥离代理认证与
//     hop-by-hop 头，只放行公共地址或管理员显式登记的精确可信 Origin。
package netguard

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const egressProxyUser = "moo"

// EgressProxy 是运行中的本机回环受保护代理。
type EgressProxy struct {
	ln     net.Listener
	token  string
	srv    *http.Server
	mu     sync.Mutex
	closed bool

	// 上游连接池（0.6.686 后续批次 P1-4）：可信 Origin 与公共目标分开两个
	// Transport，连接只会在同一信任级别内复用；可信列表变化后旧连接不会
	// 被非可信请求复用（前者走 trTrusted，后者走 trPublic）。
	trTrusted *http.Transport
	trPublic  *http.Transport

	// 观测计数（进程内累计，重启归零；GET /api/aria2/stats 读取）。
	httpOK        atomic.Int64
	httpFail      atomic.Int64
	connectOK     atomic.Int64
	connectDenied atomic.Int64
	authDenied    atomic.Int64
	methodDenied  atomic.Int64
}

// EgressStats 是受保护出站代理的累计观测快照。
type EgressStats struct {
	HTTPOK        int64 `json:"http_ok"`
	HTTPFail      int64 `json:"http_fail"`
	ConnectOK     int64 `json:"connect_ok"`
	ConnectDenied int64 `json:"connect_denied"`
	AuthDenied    int64 `json:"auth_denied"`
	MethodDenied  int64 `json:"method_denied"`
}

// Stats 返回当前累计快照（原子读，无锁）。
func (p *EgressProxy) Stats() EgressStats {
	return EgressStats{
		HTTPOK:        p.httpOK.Load(),
		HTTPFail:      p.httpFail.Load(),
		ConnectOK:     p.connectOK.Load(),
		ConnectDenied: p.connectDenied.Load(),
		AuthDenied:    p.authDenied.Load(),
		MethodDenied:  p.methodDenied.Load(),
	}
}

// newEgressTransport 构造代理专用上游连接池：保持 keep-alive 复用连接；
// DisableCompression 确保不改写 Range/Content-Length（原样透传压缩体）。
func newEgressTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
}

// NewEgressProxy 启动本机回环代理（127.0.0.1 随机端口），返回实例。
func NewEgressProxy() (*EgressProxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var b [18]byte
	if _, err := rand.Read(b[:]); err != nil {
		_ = ln.Close()
		return nil, err
	}
	p := &EgressProxy{
		ln:        ln,
		token:     hex.EncodeToString(b[:]),
		trTrusted: newEgressTransport(),
		trPublic:  newEgressTransport(),
	}
	p.srv = &http.Server{
		Handler:           http.HandlerFunc(p.handle),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = p.srv.Serve(ln) }()
	log.Printf("[aria2-egress] 本机受保护出站代理就绪: %s", ln.Addr().String())
	return p, nil
}

// Addr 返回代理监听地址（127.0.0.1:port）。
func (p *EgressProxy) Addr() string { return p.ln.Addr().String() }

// User 返回代理认证用户名。
func (p *EgressProxy) User() string { return egressProxyUser }

// Password 返回本次进程随机生成的代理口令。
func (p *EgressProxy) Password() string { return p.token }

// Close 关闭代理监听与服务。
func (p *EgressProxy) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()
	err := p.srv.Close()
	_ = p.ln.Close()
	if p.trTrusted != nil {
		p.trTrusted.CloseIdleConnections()
	}
	if p.trPublic != nil {
		p.trPublic.CloseIdleConnections()
	}
	st := p.Stats()
	log.Printf("[aria2-egress] 代理关闭统计 http_ok=%d http_fail=%d connect_ok=%d connect_denied=%d auth_denied=%d method_denied=%d",
		st.HTTPOK, st.HTTPFail, st.ConnectOK, st.ConnectDenied, st.AuthDenied, st.MethodDenied)
	return err
}

func (p *EgressProxy) authorized(r *http.Request) bool {
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(egressProxyUser+":"+p.token))
	got := r.Header.Get("Proxy-Authorization")
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (p *EgressProxy) handle(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(r) {
		p.authDenied.Add(1)
		w.Header().Set("Proxy-Authenticate", `Basic realm="moo-egress"`)
		http.Error(w, "proxy auth required", http.StatusProxyAuthRequired)
		return
	}
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		p.methodDenied.Add(1)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p.handleHTTP(w, r)
}

// dialForURL 按目标 URL 判定是否精确可信 Origin 后拨号（连接层校验 + IP 钉死）。
func dialForURL(ctx context.Context, u *url.URL, network, addr string) (net.Conn, error) {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("禁止的协议")
	}
	if originTrustedURL(u) {
		ctx = context.WithValue(ctx, allowPrivateKey{}, true)
	}
	return DialContext(ctx, network, addr)
}

func (p *EgressProxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.Host)
	if target == "" {
		target = strings.TrimSpace(r.URL.Host)
	}
	if target == "" {
		target = strings.TrimSpace(r.RequestURI)
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" || port == "" {
		http.Error(w, "bad connect target", http.StatusBadRequest)
		return
	}
	u := &url.URL{Scheme: "https", Host: net.JoinHostPort(host, port)}
	up, err := dialForURL(r.Context(), u, "tcp", u.Host)
	if err != nil {
		p.connectDenied.Add(1)
		log.Printf("[aria2-egress] 拒绝 CONNECT %s:%s: %v", host, port, err)
		http.Error(w, "egress blocked", http.StatusForbidden)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = up.Close()
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		_ = up.Close()
		return
	}
	if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		_ = conn.Close()
		_ = up.Close()
		return
	}
	if err := rw.Flush(); err != nil {
		_ = conn.Close()
		_ = up.Close()
		return
	}
	p.connectOK.Add(1)
	go func() {
		_, _ = io.Copy(up, rw)
		_ = up.Close()
		_ = conn.Close()
	}()
	_, _ = io.Copy(conn, up)
	_ = conn.Close()
	_ = up.Close()
}

func (p *EgressProxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	u := r.URL
	if u == nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		p.httpFail.Add(1)
		http.Error(w, "absolute http(s) URL required", http.StatusBadRequest)
		return
	}
	if u.User != nil {
		p.httpFail.Add(1)
		http.Error(w, "target userinfo not allowed", http.StatusBadRequest)
		return
	}
	req := r.Clone(r.Context())
	req.RequestURI = ""
	req.URL = u
	req.Host = u.Host
	req.Body = nil
	req.ContentLength = 0
	req.Header.Del("Content-Length")
	stripHopByHop(req.Header)
	// 上游连接池复用（P1-4）：可信 Origin 与普通目标分离两个 Transport，
	// 连接只会在同一信任级别内复用；每次新拨号仍由 DialContext 逐 IP 校验。
	tr := p.trPublic
	if originTrustedURL(u) {
		tr = p.trTrusted
	}
	resp, err := GuardedRoundTrip(tr, req)
	if err != nil {
		p.httpFail.Add(1)
		log.Printf("[aria2-egress] 拒绝/失败 %s %s://%s: %v", r.Method, u.Scheme, u.Host, err)
		http.Error(w, "egress blocked", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	p.httpOK.Add(1)
	dst := w.Header()
	for k, vs := range resp.Header {
		if isHopByHop(k) {
			continue
		}
		dst[k] = append([]string(nil), vs...)
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

var hopByHopHeaders = map[string]bool{
	"Connection":          true,
	"Proxy-Connection":    true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Te":                  true,
	"Trailer":             true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

func isHopByHop(k string) bool {
	return hopByHopHeaders[http.CanonicalHeaderKey(k)]
}

func stripHopByHop(h http.Header) {
	if h == nil {
		return
	}
	for _, conn := range h.Values("Connection") {
		for _, f := range strings.Split(conn, ",") {
			if f = strings.TrimSpace(f); f != "" {
				h.Del(f)
			}
		}
	}
	for k := range hopByHopHeaders {
		h.Del(k)
	}
}
