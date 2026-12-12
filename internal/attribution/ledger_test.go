package attribution

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSameVersionStrict(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.1.30", "v1.1.30", true},
		{"1.1.30", "1.1.30", true},
		{"1.1.30", "1.1.30-1", false},
		{"1.1.30", "latest-2026.10.17", false},
		{"latest-2026.10.17", "stable-2026.10.17", false},
		{"", "1.0.0", false},
	}
	for _, c := range cases {
		if got := SameVersion(c.a, c.b); got != c.want {
			t.Fatalf("SameVersion(%q,%q)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestLedgerRecordLookupForget(t *testing.T) {
	dir := t.TempDir()
	l := New(dir)
	l.Record(Entry{AppName: "magpie", Source: "Blue-Mink", Version: "1.1.30", Sha256: "abc"})

	if e, ok := l.Lookup("magpie", "1.1.30"); !ok || e.Source != "Blue-Mink" {
		t.Fatalf("lookup hit failed: %+v %v", e, ok)
	}
	if _, ok := l.Lookup("magpie", "1.1.31"); ok {
		t.Fatal("版本不等应视为失效")
	}
	if _, ok := l.Lookup("other", "1.1.30"); ok {
		t.Fatal("未记录的应用不应命中")
	}

	// 重新打开：持久化可见
	l2 := New(dir)
	if e, ok := l2.Lookup("magpie", "1.1.30"); !ok || e.Sha256 != "abc" {
		t.Fatalf("persisted lookup failed: %+v %v", e, ok)
	}
	if fi, err := os.Stat(filepath.Join(dir, "cache", "install_ledger.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("账本文件权限/存在性异常: %v %v", fi, err)
	}

	l2.Forget("magpie")
	l3 := New(dir)
	if _, ok := l3.Lookup("magpie", "1.1.30"); ok {
		t.Fatal("Forget 后不应命中")
	}
}

func TestLedgerCorruptFileDegrades(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cache", "install_ledger.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := New(dir)
	if _, ok := l.Lookup("magpie", "1.1.30"); ok {
		t.Fatal("损坏账本应按空账本处理")
	}
	l.Record(Entry{AppName: "magpie", Source: "S", Version: "1.0.0"})
	if _, ok := l.Lookup("magpie", "1.0.0"); !ok {
		t.Fatal("损坏后应能重建账本")
	}
}
