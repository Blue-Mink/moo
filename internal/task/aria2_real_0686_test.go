package task

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestRealAria2ViaGuardProxy0686 仅在本机显式提供真实 aria2c 时运行：
// MOO_TEST_REAL_ARIA2=/usr/trim/bin/trim-aria2c go test ./internal/task -run TestRealAria2ViaGuardProxy0686 -v
// 验证 HTTP 与 HTTPS(CONNECT) 两条链路均经本机受保护代理真实下载成功（CI 无 aria2 自动跳过）。
func TestRealAria2ViaGuardProxy0686(t *testing.T) {
	realBin := os.Getenv("MOO_TEST_REAL_ARIA2")
	if realBin == "" {
		t.Skip("未设置 MOO_TEST_REAL_ARIA2，跳过真实 aria2 集成测试")
	}
	payload := bytes.Repeat([]byte("moo-aria2-guard-0686-"), 160000) // ~3.4MB
	dir := t.TempDir()
	caFile, tlsCfg := makeTestCA0686(t, dir)
	var hits int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua := r.UserAgent()
		if !strings.Contains(ua, "aria2") {
			http.Error(w, "only aria2 allowed", http.StatusForbidden)
			return
		}
		atomic.AddInt32(&hits, 1)
		http.ServeContent(w, r, "pkg.fpk", time.Unix(1700000000, 0), bytes.NewReader(payload))
	})
	mkWrapper := func(name string, extra ...string) string {
		p := filepath.Join(dir, name)
		body := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> '" + p + ".args'\nexec '" + realBin + "'"
		for _, x := range extra {
			body += " '" + x + "'"
		}
		body += " \"$@\"\n"
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	runOne := func(label, outName string, srvURL string, wrapper string) {
		t.Helper()
		e := NewEngine(wrapper)
		defer e.Close()
		var fails []string
		dest := filepath.Join(dir, outName)
		err := e.Download(context.Background(), DownloadOpts{
			DestPath:   dest,
			Candidates: []string{srvURL + "/pkg.fpk"},
			SizeBytes:  int64(len(payload)),
			AllowAria2: true,
			OnFail: func(candidate, stage string, derr error) {
				fails = append(fails, stage+": "+derr.Error())
			},
		})
		if err != nil {
			t.Fatalf("[%s] 下载失败: %v | aria2 fails=%v", label, err, fails)
		}
		if len(fails) > 0 {
			t.Fatalf("[%s] aria2 不应失败回退: %v", label, fails)
		}
		got, _ := os.ReadFile(dest)
		if !bytes.Equal(got, payload) {
			t.Fatalf("[%s] 内容大小/字节不一致: got=%d want=%d", label, len(got), len(payload))
		}
		args, _ := os.ReadFile(wrapper + ".args")
		if !strings.Contains(string(args), "--all-proxy=http://127.0.0.1:") ||
			!strings.Contains(string(args), "--all-proxy-passwd=") || !strings.Contains(string(args), "--no-conf=true") {
			t.Fatalf("[%s] aria2 参数缺少受保护代理设置:\n%s", label, args)
		}
		if strings.Contains(string(args), "--all-proxy=http://moo:") {
			t.Fatalf("[%s] 代理口令不应嵌入 URL: %s", label, args)
		}
		// P1-4：必须真的经本机受保护代理（此前继承 no_proxy 导致绕过、计数全 0 假通过）
		st := e.Stats()
		if st.Egress == nil {
			t.Fatalf("[%s] 未启动受保护出站代理", label)
		}
		if label == "http" && st.Egress.HTTPOK < 1 {
			t.Fatalf("[%s] 真实 aria2 未经受保护代理转发: %+v", label, *st.Egress)
		}
		if label == "https" && st.Egress.ConnectOK < 1 {
			t.Fatalf("[%s] 真实 aria2 未经代理 CONNECT: %+v", label, *st.Egress)
		}
	}
	// HTTP 经代理普通请求
	hs := httptest.NewServer(handler)
	defer hs.Close()
	runOne("http", "out-http.fpk", hs.URL, mkWrapper("aria2-http.sh"))
	// HTTPS 经代理 CONNECT（自签 CA 只加在测试 wrapper 的 --ca-certificate；不关证书校验）
	ts := httptest.NewUnstartedServer(handler)
	ts.TLS = tlsCfg
	ts.StartTLS()
	defer ts.Close()
	runOne("https", "out-https.fpk", ts.URL, mkWrapper("aria2-https.sh", "--ca-certificate="+caFile))
	if atomic.LoadInt32(&hits) < 2 {
		t.Fatalf("本地测试服务器未收到 aria2 请求: hits=%d", hits)
	}
}

func makeTestCA0686(t *testing.T, dir string) (string, *tls.Config) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "moo-test-ca-0686"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(dir, "test-ca.pem")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	leafKeyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: leafKeyDER})
	keyPair, err := tls.X509KeyPair(leafPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return caFile, &tls.Config{Certificates: []tls.Certificate{keyPair}}
}
