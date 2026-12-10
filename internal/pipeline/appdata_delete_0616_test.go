package pipeline

import (
	"os"
	"path/filepath"
	"testing"
)

// 0.6.616（审计 C1）：从公开入口覆盖 RemoveAppDataDirs（此前 0% 覆盖）。
// 通过测试缝把「卷根」换成 t.TempDir()，生产默认仍只认 /volN/@appdata。
func withTempAppDataRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	parent := filepath.Join(dir, "vol1", "@appdata")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	oldFn, oldOK := appDataParentsFn, appDataParentOK
	appDataParentsFn = func() ([]string, error) { return []string{parent}, nil }
	appDataParentOK = func(p string) bool {
		return filepath.Base(p) == "@appdata" && filepath.Base(filepath.Dir(p)) == "vol1"
	}
	t.Cleanup(func() { appDataParentsFn, appDataParentOK = oldFn, oldOK })
	return parent
}

func TestRemoveAppDataDirsPublicEntry_0616(t *testing.T) {
	parent := withTempAppDataRoot(t)

	// 1) 正常删除
	app := filepath.Join(parent, "demo")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "cfg.json"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveAppDataDirs("demo")
	if err != nil || len(removed) != 1 || removed[0] != app {
		t.Fatalf("应删除 %s，removed=%v err=%v", app, removed, err)
	}
	if _, err := os.Stat(app); !os.IsNotExist(err) {
		t.Fatalf("目录仍在: %v", err)
	}

	// 2) 不存在视为成功
	if removed, err := RemoveAppDataDirs("gone"); err != nil || len(removed) != 0 {
		t.Fatalf("不存在应成功且不删任何东西: removed=%v err=%v", removed, err)
	}

	// 3) 符号链接跳过，且不跟随删除目标
	outside := filepath.Join(filepath.Dir(parent), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("环境不支持符号链接: %v", err)
	}
	if removed, err := RemoveAppDataDirs("linked"); err != nil || len(removed) != 0 {
		t.Fatalf("符号链接应跳过: removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("链接目标被误删: %v", err)
	}

	// 4) 非法名一律拒绝
	for _, name := range []string{"", ".", "..", "../x", "a/b", `a\b`, "a..b"} {
		if removed, err := RemoveAppDataDirs(name); err == nil || len(removed) != 0 {
			t.Fatalf("非法名 %q 应拒绝: removed=%v err=%v", name, removed, err)
		}
	}
}
