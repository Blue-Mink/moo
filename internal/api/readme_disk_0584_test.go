package api

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 0.6.584 缺陷 ④ 回归：正文在 Put 时即落盘，不再依赖 Flush 的内存快照。
// 此前 >readmeMemEntryMax 的 README 不进内存 → 磁盘只有 index.json，
// 重启后条目读不到文件即被删。

func readmeBodyFiles(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读目录失败: %v", err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".md") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestReadmeLargeEntryPersistedImmediately_0584(t *testing.T) {
	dir := t.TempDir()
	st := newReadmeStore(dir)
	big := bytes.Repeat([]byte("x"), readmeMemEntryMax+1024)
	key := "readme2|http://disk.local/big"
	st.Put(key, big, "text/markdown")
	if files := readmeBodyFiles(t, dir); len(files) != 1 {
		t.Fatalf("大 README 未立即落盘：正文文件 %v（期望 1 个）", files)
	}
	// 索引落盘（生产由 saver 周期性 Flush；stop 时也会 Flush）后，模拟重启冷加载。
	st.Flush()
	st2 := newReadmeStore(dir)
	body, _, ok, _ := st2.GetMeta(key)
	if !ok || !bytes.Equal(body, big) {
		t.Fatalf("重启后读不回大 README：ok=%v len=%d want=%d", ok, len(body), len(big))
	}
}

func TestReadmeSmallEntryPersistedImmediately_0584(t *testing.T) {
	dir := t.TempDir()
	st := newReadmeStore(dir)
	st.Put("readme2|http://disk.local/small", []byte("# small"), "text/markdown")
	if files := readmeBodyFiles(t, dir); len(files) != 1 {
		t.Fatalf("小 README 未立即落盘：%v", files)
	}
	// tmp 文件必须已被 rename 掉
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("残留临时文件: %s", e.Name())
		}
	}
}

// 缓存目录尚不存在（首次抓取、Flush 还没跑过）时也必须落盘成功。
func TestReadmePutCreatesCacheDir_0584(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "readmes")
	st := newReadmeStore(dir)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("前提：目录应不存在（stat err=%v）", err)
	}
	st.Put("readme2|http://disk.local/first", []byte("# first"), "text/markdown")
	if files := readmeBodyFiles(t, dir); len(files) != 1 {
		t.Fatalf("目录不存在时未落盘：%v", files)
	}
}
