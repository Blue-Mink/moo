package netguard

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestEgressProxyBlocksPrivateAndRebind0686(t *testing.T) {
	SetTrustedOrigins(nil)
	oldDial, oldLookup := dialBase, dnsLookup
	defer func() { dialBase, dnsLookup = oldDial, oldLookup }()
	var mu sync.Mutex
	var dialed []string
	dialBase = func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		return nil, io.EOF
	}
	dnsLookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "rebind.example":
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		case "public.example":
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		}
		return nil, io.EOF
	}
	p, err := NewEgressProxy()
	if err != nil {
		t.Fatalf("NewEgressProxy: %v", err)
	}
	defer p.Close()
	pu, _ := url.Parse("http://" + egressProxyUser + ":" + p.Password() + "@" + p.Addr())
	hc := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true}}
	for _, target := range []string{"http://127.0.0.1:38100/x", "http://rebind.example/x"} {
		resp, err := hc.Get(target)
		if err == nil {
			st := resp.StatusCode
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if st < 400 {
				t.Errorf("%s 应为代理拒绝，实际 %d", target, st)
			}
		}
	}
	// 未认证请求 407
	raw, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	_, _ = raw.Write([]byte("GET http://public.example/x HTTP/1.1\r\nHost: public.example\r\n\r\n"))
	line, _ := bufio.NewReader(raw).ReadString('\n')
	_ = raw.Close()
	if !strings.Contains(line, "407") {
		t.Fatalf("无代理认证应 407，实际: %q", line)
	}
	// CONNECT 私有目标 403
	raw, err = net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	auth := "Basic " + base64Std(egressProxyUser+":"+p.Password())
	_, _ = raw.Write([]byte("CONNECT 127.0.0.1:443 HTTP/1.1\r\nHost: 127.0.0.1:443\r\nProxy-Authorization: " + auth + "\r\n\r\n"))
	line, _ = bufio.NewReader(raw).ReadString('\n')
	_ = raw.Close()
	if !strings.Contains(line, "403") {
		t.Fatalf("CONNECT 私有目标应 403，实际: %q", line)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dialed) != 0 {
		t.Fatalf("被拒目标不得拨号: %v", dialed)
	}
}

func TestEgressProxyHTTPAndConnect0686(t *testing.T) {
	SetTrustedOrigins(nil)
	oldDial, oldLookup := dialBase, dnsLookup
	defer func() { dialBase, dnsLookup = oldDial, oldLookup }()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Errorf("代理认证头不得外泄")
		}
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, "http://127.0.0.1:1/evil", http.StatusFound)
			return
		}
		if r.URL.Path == "/trusted" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		}
		if r.Header.Get("Range") != "bytes=0-3" {
			t.Errorf("Range 头应透传，实际 %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes 0-3/10")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("abcd"))
	}))
	defer up.Close()
	upAddr := strings.TrimPrefix(up.URL, "http://")
	upPort := strings.TrimPrefix(up.URL, "http://127.0.0.1:")
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { _, _ = io.Copy(c, c); _ = c.Close() }(c)
		}
	}()
	eAddr := echo.Addr().String()
	dnsLookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		if host == "public.example" {
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		}
		return nil, io.EOF
	}
	var mu sync.Mutex
	var dialed []string
	dialBase = func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		switch {
		case addr == "93.184.216.34:80":
			return net.Dial("tcp", upAddr)
		case addr == "93.184.216.34:443":
			return net.Dial("tcp", eAddr)
		default:
			return net.Dial("tcp", addr)
		}
	}
	p, err := NewEgressProxy()
	if err != nil {
		t.Fatalf("NewEgressProxy: %v", err)
	}
	defer p.Close()
	pu, _ := url.Parse("http://" + egressProxyUser + ":" + p.Password() + "@" + p.Addr())
	hc := &http.Client{
		Transport:     &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, _ := http.NewRequest(http.MethodGet, "http://public.example/pkg?x=1", nil)
	req.Header.Set("Range", "bytes=0-3")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("HTTP via proxy: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "abcd" || resp.Header.Get("Content-Range") != "bytes 0-3/10" {
		t.Fatalf("代理响应不符: %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Range"))
	}
	// 302 原样回传，不跟随；下一跳私有地址经代理会被拒
	resp2, err := hc.Get("http://public.example/redir")
	if err != nil {
		t.Fatalf("redir via proxy: %v", err)
	}
	loc := resp2.Header.Get("Location")
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusFound || loc == "" {
		t.Fatalf("应收 302 不跟随: %d loc=%q", resp2.StatusCode, loc)
	}
	// CONNECT 隧道
	raw, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	auth := "Basic " + base64Std(egressProxyUser+":"+p.Password())
	_, _ = raw.Write([]byte("CONNECT public.example:443 HTTP/1.1\r\nHost: public.example:443\r\nProxy-Authorization: " + auth + "\r\n\r\n"))
	br := bufio.NewReader(raw)
	line, err := br.ReadString('\n')
	if err != nil || !strings.Contains(line, "200") {
		t.Fatalf("CONNECT 应 200: %q err=%v", line, err)
	}
	for {
		l, err := br.ReadString('\n')
		if err != nil || l == "\r\n" {
			break
		}
	}
	_, _ = raw.Write([]byte("ping"))
	buf := make([]byte, 4)
	_, err = io.ReadFull(br, buf)
	_ = raw.Close()
	if err != nil || string(buf) != "ping" {
		t.Fatalf("CONNECT 隧道回显失败: %q err=%v", buf, err)
	}
	mu.Lock()
	gotDial := append([]string(nil), dialed...)
	mu.Unlock()
	if len(gotDial) < 2 || gotDial[0] != "93.184.216.34:80" || gotDial[len(gotDial)-1] != "93.184.216.34:443" {
		t.Fatalf("应拨号到钉死公共 IP：%v", gotDial)
	}
	// 可信精确 origin（私有地址）仅在精确 origin 放行
	SetTrustedOrigins(func() []Origin { return []Origin{{Scheme: "http", Host: "127.0.0.1", Port: upPort}} })
	defer SetTrustedOrigins(nil)
	resp3, err := hc.Get(up.URL + "/trusted")
	if err != nil {
		t.Fatalf("可信 origin 应放行: %v", err)
	}
	_ = resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("可信 origin 响应异常: %d", resp3.StatusCode)
	}
}

func base64Std(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}
