package api

import (
	"os"
	"path/filepath"
	"testing"
)

// 0.6.617：缓存清理只删了部分文件时，必须按文件名精确 forget（PurgeFiles）；
// 磁盘上不在索引里的孤儿正文由 reconcileDisk 收敛。

func TestReadmePurgeFilesKeepsOthers_0617(t *testing.T) {
	dir := t.TempDir()
	st := newReadmeStore(dir)
	kA, kB := "readme2|http://a/x", "readme2|http://b/y"
	st.Put(kA, []byte("# a"), "text/markdown")
	st.Put(kB, []byte("# b"), "text/markdown")
	if files := readmeBodyFiles(t, dir); len(files) != 2 {
		t.Fatalf("前置：正文文件数 %d（期望 2）", len(files))
	}
	st.mu.Lock()
	fileA := st.index[kA].File
	st.mu.Unlock()
	if fileA == "" {
		t.Fatal("前置：拿不到 A 的磁盘文件名")
	}

	st.PurgeFiles(map[string]bool{fileA: true})

	if _, _, ok, _ := st.GetMeta(kA); ok {
		t.Fatal("被 purge 的条目仍可读（索引未移除）")
	}
	if _, _, ok, _ := st.GetMeta(kB); !ok {
		t.Fatal("未被清理的条目被连带丢掉")
	}
	st.PurgeFiles(nil)
	st.PurgeFiles(map[string]bool{})
	if _, _, ok, _ := st.GetMeta(kB); !ok {
		t.Fatal("空集合 purge 影响了现有条目")
	}
}

func TestReadmeReconcileDeletesOrphans_0617(t *testing.T) {
	dir := t.TempDir()
	st := newReadmeStore(dir)
	key := "readme2|http://a/keep"
	st.Put(key, []byte("# keep"), "text/markdown")
	orphan := filepath.Join(dir, "orphan-deadbeef.md")
	if err := os.WriteFile(orphan, []byte("never indexed"), 0o644); err != nil {
		t.Fatal(err)
	}

	st.reconcileDisk()

	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("孤儿正文未被删除: err=%v", err)
	}
	if _, _, ok, _ := st.GetMeta(key); !ok {
		t.Fatal("被索引引用的正文被误删")
	}
}

func TestReadmeReconcileDropsMissingIndex_0617(t *testing.T) {
	dir := t.TempDir()
	st := newReadmeStore(dir)
	key := "readme2|http://a/gone"
	st.Put(key, []byte("# gone"), "text/markdown")
	st.mu.Lock()
	file := st.index[key].File
	st.mu.Unlock()
	if err := os.Remove(filepath.Join(dir, file)); err != nil {
		t.Fatal(err)
	}

	st.reconcileDisk()

	st.mu.Lock()
	_, still := st.index[key]
	st.mu.Unlock()
	if still {
		t.Fatal("文件缺失的索引条目未被清掉（会反复回源）")
	}
	if _, _, ok, _ := st.GetMeta(key); ok {
		t.Fatal("文件缺失仍报缓存命中")
	}
}
