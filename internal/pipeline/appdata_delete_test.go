package pipeline

// 0.6.615：卸载「删除数据」的 Moo 侧删除逻辑用例。
// 反向验证：把 removeAppDataDirsIn 改成无条件 RemoveAll（去掉 validAppDataName /
// parentOK / 符号链接判断），本文件至少一条会 FAIL。

import (
	"os"
	"path/filepath"
	"testing"
)

func dataParent(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "vol1", "@appdata")
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func onlyAppdata(p string) bool { return filepath.Base(p) == "@appdata" }

func TestRemoveAppDataDirs0615(t *testing.T) {
	// ① 正常删除：只删目标应用目录，兄弟目录不动
	parent := dataParent(t)
	target := filepath.Join(parent, "demo")
	sibling := filepath.Join(parent, "other")
	for _, d := range []string{target, sibling} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "f.txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := removeAppDataDirsIn("demo", []string{parent}, onlyAppdata)
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if len(removed) != 1 || removed[0] != target {
		t.Fatalf("期望删掉 %s，实际 %v", target, removed)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("目标目录应已删除")
	}
	if _, err := os.Stat(sibling); err != nil {
		t.Fatalf("兄弟目录不能被动: %v", err)
	}

	// ② 目录不存在 = 成功（平台可能已删过）
	if removed, err := removeAppDataDirsIn("demo", []string{parent}, onlyAppdata); err != nil || len(removed) != 0 {
		t.Fatalf("不存在应视为成功: removed=%v err=%v", removed, err)
	}

	// ③ 不安全的应用名：一律拒绝且不删任何东西
	keep := filepath.Join(parent, "keep")
	if err := os.MkdirAll(keep, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", ".", "..", "../keep", "a/b", "a\\b", "x..y"} {
		if _, err := removeAppDataDirsIn(bad, []string{parent}, onlyAppdata); err == nil {
			t.Fatalf("应用名 %q 应被拒绝", bad)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("拒绝路径时不能删除任何目录: %v", err)
	}
}

func TestRemoveAppDataDirsSkipsSymlinkAndForeignParent0615(t *testing.T) {
	parent := dataParent(t)
	realDir := filepath.Join(t.TempDir(), "real-data")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "secret.txt"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "linked")
	if err := os.Symlink(realDir, link); err != nil {
		t.Fatal(err)
	}
	removed, err := removeAppDataDirsIn("linked", []string{parent}, onlyAppdata)
	if err != nil || len(removed) != 0 {
		t.Fatalf("符号链接必须跳过: removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(realDir, "secret.txt")); err != nil {
		t.Fatalf("符号链接指向的真实数据不能被删: %v", err)
	}

	// 非 @appdata 父目录：必须跳过
	foreign := filepath.Join(t.TempDir(), "not-appdata")
	if err := os.MkdirAll(filepath.Join(foreign, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if removed, err := removeAppDataDirsIn("demo", []string{foreign}, onlyAppdata); err != nil || len(removed) != 0 {
		t.Fatalf("外来父目录必须跳过: removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(foreign, "demo")); err != nil {
		t.Fatalf("外来目录不能删: %v", err)
	}
}

func TestProductionDataParentOK0615(t *testing.T) {
	cases := map[string]bool{
		"/vol1/@appdata":     true,
		"/vol12/@appdata":    true,
		"/tmp/@appdata":      false,
		"/vol1/other":        false,
		"/vol1/@appdata/sub": false,
	}
	for p, want := range cases {
		if got := productionDataParentOK(p); got != want {
			t.Fatalf("productionDataParentOK(%q)=%v 期望 %v", p, got, want)
		}
	}
}
