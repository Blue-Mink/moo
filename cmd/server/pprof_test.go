package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// P1 反向验证要点：默认（既无 env 也无标记文件）必须**不监听**。
func TestPprofDefaultOff(t *testing.T) {
	dir := t.TempDir()
	addr, why := pprofListenAddr(func(string) string { return "" }, os.ReadFile, dir)
	if addr != "" {
		t.Fatalf("默认必须关闭，实际 addr=%q", addr)
	}
	if why == "" {
		t.Fatal("关闭原因不应为空（排障要能看懂）")
	}
}

func TestPprofEnvWins(t *testing.T) {
	dir := t.TempDir()
	// 标记文件存在时，env 仍优先
	if err := os.WriteFile(filepath.Join(dir, "pprof.enable"), []byte("38999"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		if k == "MOO_PPROF_PORT" {
			return "38123"
		}
		return ""
	}
	addr, _ := pprofListenAddr(env, os.ReadFile, dir)
	if addr != "127.0.0.1:38123" {
		t.Fatalf("env 应优先: %q", addr)
	}
}

func TestPprofEnvOff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pprof.enable"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"0", "off", "OFF"} {
		env := func(string) string { return v }
		if addr, _ := pprofListenAddr(env, os.ReadFile, dir); addr != "" {
			t.Fatalf("MOO_PPROF_PORT=%q 应显式关闭，实际 %q", v, addr)
		}
	}
}

func TestPprofMarkerFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "pprof.enable")
	if err := os.WriteFile(p, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if addr, _ := pprofListenAddr(func(string) string { return "" }, os.ReadFile, dir); addr != "127.0.0.1:38101" {
		t.Fatalf("空标记文件应回落 38101，实际 %q", addr)
	}
	if err := os.WriteFile(p, []byte("39001\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if addr, _ := pprofListenAddr(func(string) string { return "" }, os.ReadFile, dir); addr != "127.0.0.1:39001" {
		t.Fatalf("标记文件端口应生效，实际 %q", addr)
	}
}

func TestPprofInvalidKeepsOff(t *testing.T) {
	dir := t.TempDir()
	cases := []string{"abc", "80", "0", "70000", "38101x", "-1"}
	for _, v := range cases {
		if err := os.WriteFile(filepath.Join(dir, "pprof.enable"), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		if addr, _ := pprofListenAddr(func(string) string { return "" }, os.ReadFile, dir); addr != "" {
			t.Fatalf("非法内容 %q 必须保持关闭，实际 %q", v, addr)
		}
	}
	// 标记文件存在但读不了（权限/IO）→ 关闭，且不 panic
	addr, _ := pprofListenAddr(func(string) string { return "" }, func(string) ([]byte, error) {
		return nil, errors.New("permission denied")
	}, dir)
	if addr != "" {
		t.Fatalf("读取失败必须保持关闭，实际 %q", addr)
	}
}
