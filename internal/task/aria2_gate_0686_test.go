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

func TestUntrustedDownloadSkipsAria2ByDefault0686(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "aria2-invoked")
	argsFile := filepath.Join(dir, "aria2-args")
	script := filepath.Join(dir, "fake-aria2c")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsFile + "'\ntouch '" + marker + "'\nexit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello-safe-download"))
	}))
	defer srv.Close()

	e := NewEngine(script)
	defer e.Close()
	if e.Aria2Bin != script {
		t.Fatalf("Aria2Bin 未注入: %q", e.Aria2Bin)
	}
	// 默认（AllowAria2=false）：不调用 aria2，走内置 Go 通道
	out1 := filepath.Join(dir, "out1.fpk")
	err := e.Download(context.Background(), DownloadOpts{
		DestPath:   out1,
		Candidates: []string{srv.URL + "/pkg.fpk"},
	})
	if err != nil {
		t.Fatalf("默认安全通道下载失败: %v", err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("AllowAria2=false 时仍调用了 aria2")
	}
	got, _ := os.ReadFile(out1)
	if string(got) != "hello-safe-download" {
		t.Fatalf("内置通道内容异常: %q", got)
	}
	// 显式 AllowAria2=true：经本机受保护代理尝试 aria2；假脚本不产文件 → 回退内置通道
	out2 := filepath.Join(dir, "out2.fpk")
	err = e.Download(context.Background(), DownloadOpts{
		DestPath:   out2,
		Candidates: []string{srv.URL + "/pkg.fpk"},
		AllowAria2: true,
	})
	if err != nil {
		t.Fatalf("AllowAria2=true 回退失败: %v", err)
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatal("AllowAria2=true 应尝试 aria2（测试装置未生效）")
	}
	argsRaw, _ := os.ReadFile(argsFile)
	args := string(argsRaw)
	for _, want := range []string{"--no-conf=true\n", "--all-proxy=http://127.0.0.1:", "--all-proxy-user=moo\n", "--all-proxy-passwd="} {
		if !strings.Contains(args, want) {
			t.Fatalf("aria2 参数缺少 %q:\n%s", want, args)
		}
	}
}

func TestAria2ErrorRedactsProxyPassword0686(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "aria2-args")
	script := filepath.Join(dir, "fake-aria2c")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsFile + "'\nprintf '%s\\n' \"$@\" >&2\nexit 1\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fallback-ok"))
	}))
	defer srv.Close()
	e := NewEngine(script)
	defer e.Close()
	var failErr string
	out := filepath.Join(dir, "out.fpk")
	err := e.Download(context.Background(), DownloadOpts{
		DestPath:   out,
		Candidates: []string{srv.URL + "/pkg.fpk"},
		AllowAria2: true,
		OnFail: func(candidate, stage string, derr error) {
			if strings.Contains(derr.Error(), "aria2") {
				failErr = derr.Error()
			}
		},
	})
	if err != nil {
		t.Fatalf("回退内置通道应成功: %v", err)
	}
	raw, _ := os.ReadFile(argsFile)
	var token string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "--all-proxy-passwd=") {
			token = strings.TrimPrefix(line, "--all-proxy-passwd=")
		}
	}
	if token == "" {
		t.Fatalf("未取得代理口令:\n%s", raw)
	}
	if failErr == "" {
		t.Fatal("未捕获 aria2 失败错误")
	}
	if strings.Contains(failErr, token) {
		t.Fatalf("错误信息泄漏代理口令: %s", failErr)
	}
}
