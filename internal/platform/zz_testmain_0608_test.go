package platform

// 2026-12-08 审计 F2：qwenpaw 沙箱的 TMPDIR 很长，t.TempDir() 拼出的
// unix socket 路径会超过 108 字节 → bind: invalid argument（环境性假失败）。
// 测试统一改用 /tmp 下的短目录（生产路径不受影响）。
// 真机/CI 的 /tmp 若不可用仍会直接失败，避免静默跳过。

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("/tmp", "mpt")
	if err != nil {
		fmt.Fprintf(os.Stderr, "创建短临时目录失败: %v\n", err)
		os.Exit(1)
	}
	old, had := os.LookupEnv("TMPDIR")
	os.Setenv("TMPDIR", dir)
	code := m.Run()
	if had {
		os.Setenv("TMPDIR", old)
	} else {
		os.Unsetenv("TMPDIR")
	}
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
