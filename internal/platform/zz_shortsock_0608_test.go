package platform

import (
	"os"
	"path/filepath"
	"testing"
)

// shortSock 返回一个极短的 unix socket 路径（≤40 字节）。
// 部分用例名很长，t.TempDir() 拼出的路径会超过 kernel 的 108 字节上限。
func shortSock(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "s")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "d.sock")
}
