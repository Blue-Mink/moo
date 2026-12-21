package task

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAria2CleanEnvP1(t *testing.T) {
	in := []string{"PATH=/bin", "http_proxy=http://p:1", "HTTPS_PROXY=http://p:1", "no_proxy=127.0.0.1", "NO_PROXY=localhost", "ALL_PROXY=socks5://p:2", "HOME=/root"}
	out := aria2CleanEnv(in)
	joined := strings.Join(out, ",")
	for _, leak := range []string{"_proxy=", "_PROXY=", "no_proxy", "NO_PROXY"} {
		if strings.Contains(joined, leak) {
			t.Errorf("清理后仍含代理环境 %q: %s", leak, joined)
		}
	}
	if !strings.Contains(joined, "PATH=/bin") || !strings.Contains(joined, "HOME=/root") {
		t.Errorf("非代理环境被误删: %s", joined)
	}
}

func TestEngineAria2StatsP1(t *testing.T) {
	dir := t.TempDir()
	failScript := filepath.Join(dir, "fake-fail")
	if err := os.WriteFile(failScript, []byte("#!/bin/sh\nprintf 'boom\\n' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fallback-body"))
	}))
	defer srv.Close()
	e := NewEngine(failScript)
	e.MinAria2Bytes = 1
	defer e.Close()
	out := filepath.Join(dir, "out.fpk")
	if err := e.Download(context.Background(), DownloadOpts{
		DestPath:   out,
		Candidates: []string{srv.URL + "/pkg.fpk"},
		SizeBytes:  13,
		AllowAria2: true,
	}); err != nil {
		t.Fatalf("回退下载应成功: %v", err)
	}
	st := e.Stats()
	if st.Aria2Attempts != 1 || st.Aria2Failed != 1 || st.Aria2Fallback != 1 || st.Aria2Success != 0 {
		t.Fatalf("回退计数不符: %+v", st)
	}
	if st.LastFallback == "" || strings.Contains(st.LastFallback, "boom") == false {
		t.Errorf("最近回退原因应含 aria2 错误摘要: %q", st.LastFallback)
	}
	if st.Egress == nil {
		t.Fatal("回退路径也应已启动受保护出站代理（Egress 统计应非 nil）")
	}
	// 成功路径：假 aria2 按 -d/-o 写出文件
	okScript := filepath.Join(dir, "fake-ok")
	body := "#!/bin/sh\nd=''; o=''\nwhile [ $# -gt 0 ]; do case \"$1\" in -d) shift; d=\"$1\";; -o) shift; o=\"$1\";; esac; shift; done\nprintf 'aria2-ok' > \"$d/$o\"\nexit 0\n"
	if err := os.WriteFile(okScript, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	e2 := NewEngine(okScript)
	e2.MinAria2Bytes = 1
	defer e2.Close()
	out2 := filepath.Join(dir, "out2.fpk")
	if err := e2.Download(context.Background(), DownloadOpts{
		DestPath:   out2,
		Candidates: []string{srv.URL + "/pkg.fpk"},
		AllowAria2: true,
	}); err != nil {
		t.Fatalf("aria2 成功路径应完成: %v", err)
	}
	st2 := e2.Stats()
	if st2.Aria2Attempts != 1 || st2.Aria2Success != 1 || st2.Aria2Failed != 0 || st2.Aria2Fallback != 0 {
		t.Fatalf("成功计数不符: %+v", st2)
	}
}
