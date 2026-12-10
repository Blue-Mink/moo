package api

import (
	"os"
	"path/filepath"
	"testing"
)

// 0.6.614 B1：按路径安装的入参校验。
func TestValidateLocalFpkPathIn_0614(t *testing.T) {
	root := t.TempDir()
	good := filepath.Join(root, "demo_1.0.0_x86.fpk")
	if err := os.WriteFile(good, make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	txt := filepath.Join(root, "note.txt")
	_ = os.WriteFile(txt, []byte("x"), 0o644)
	empty := filepath.Join(root, "empty.fpk")
	_ = os.WriteFile(empty, nil, 0o644)

	if abs, err := validateLocalFpkPathIn(good, root); err != nil || abs != good {
		t.Fatalf("合法包应通过: abs=%q err=%v", abs, err)
	}
	for name, raw := range map[string]string{
		"空路径":   "",
		"相对路径":  "demo.fpk",
		"非 fpk": txt,
		"空文件":   empty,
		"不存在":   filepath.Join(root, "missing.fpk"),
	} {
		if _, err := validateLocalFpkPathIn(raw, root); err == nil {
			t.Errorf("%s 应被拒绝: %q", name, raw)
		}
	}
	// 软链逃逸：链接在 root 内、指向 root 外 → 解析后 must 被拒
	outside := filepath.Join(t.TempDir(), "x.fpk")
	_ = os.WriteFile(outside, make([]byte, 10), 0o644)
	link := filepath.Join(root, "link.fpk")
	if err := os.Symlink(outside, link); err == nil {
		if _, err := validateLocalFpkPathIn(link, root); err == nil {
			t.Error("软链指向 root 外应被拒绝")
		}
	}
	// 卷根口径：/vol1 通过、/volume 与 /vol 不通过（0.6.614 首次部署实测回归）
	if !localFpkWithinRoot("/vol1/@appdata/a.fpk", "/vol") {
		t.Error("/vol1 应判为卷内")
	}
	if !localFpkWithinRoot("/vol12/a.fpk", "/vol") {
		t.Error("/vol12 应判为卷内")
	}
	for _, bad := range []string{"/volume/a.fpk", "/vol/a.fpk", "/vol1", "/tmp/a.fpk"} {
		if localFpkWithinRoot(bad, "/vol") {
			t.Errorf("%s 不应判为卷内", bad)
		}
	}
	// 目录不得当安装包
	dirPath := filepath.Join(root, "dir.fpk")
	_ = os.Mkdir(dirPath, 0o755)
	if _, err := validateLocalFpkPathIn(dirPath, root); err == nil {
		t.Error("目录应被拒绝")
	}
}
