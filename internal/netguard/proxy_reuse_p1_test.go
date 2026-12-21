package netguard

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestEgressProxyReuseAndStatsP1(t *testing.T) {
	SetTrustedOrigins(nil)
	oldDial, oldLookup := dialBase, dnsLookup
	defer func() { dialBase, dnsLookup = oldDial, oldLookup }()
	var mu sync.Mutex
	newConns := 0
	up := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok-" + r.URL.Path))
	}))
	up.Config.ConnState = func(c net.Conn, st http.ConnState) {
		if st == http.StateNew {
			mu.Lock()
			newConns++
			mu.Unlock()
		}
	}
	up.Start()
	defer up.Close()
	upAddr := strings.TrimPrefix(up.URL, "http://")
	dnsLookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		if host == "public.example" {
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		}
		return nil, io.EOF
	}
	dialBase = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "93.184.216.34:80" {
			return net.Dial("tcp", upAddr)
		}
		return net.Dial("tcp", addr)
	}
	p, err := NewEgressProxy()
	if err != nil {
		t.Fatalf("NewEgressProxy: %v", err)
	}
	defer p.Close()
	pu, _ := url.Parse("http://" + egressProxyUser + ":" + p.Password() + "@" + p.Addr())
	hc := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	for _, path := range []string{"/a", "/b"} {
		resp, err := hc.Get("http://public.example" + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != "ok-"+path {
			t.Fatalf("响应不符: %q", body)
		}
	}
	mu.Lock()
	gotConns := newConns
	mu.Unlock()
	if gotConns != 1 {
		t.Errorf("上游连接应复用为 1 条，实际新建 %d 条", gotConns)
	}
	st := p.Stats()
	if st.HTTPOK != 2 || st.HTTPFail != 0 {
		t.Errorf("HTTP 统计不符: %+v", st)
	}
	// 私有目标拒绝 → HTTPFail++
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:1/x", nil)
	rec := httptest.NewRecorder()
	p.handleHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Errorf("私有目标应 502，实际 %d", rec.Code)
	}
	// 未认证 → AuthDenied++
	raw, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	_, _ = raw.Write([]byte("GET http://public.example/x HTTP/1.1\r\nHost: public.example\r\n\r\n"))
	_, _ = bufio.NewReader(raw).ReadString('\n')
	_ = raw.Close()
	st2 := p.Stats()
	if st2.HTTPFail != 1 || st2.AuthDenied != 1 || st2.HTTPOK != 2 {
		t.Errorf("拒绝统计不符: %+v", st2)
	}
}
