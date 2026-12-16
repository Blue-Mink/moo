package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withMkdirFixture0681(t *testing.T) string {
	t.Helper()
	root := setupFsBrowseFixture0680(t)
	oldRoot, oldNames := fsBrowseVolRoot, fsBrowseVolumeNames
	t.Cleanup(func() { fsBrowseVolRoot, fsBrowseVolumeNames = oldRoot, oldNames })
	fsBrowseVolRoot = func(vol string) string { return filepath.Join(root, vol) }
	fsBrowseVolumeNames = func() []string { return []string{"vol1", "vol2"} }
	return root
}

func callFsMkdir0681(t *testing.T, parent, name string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"parent": parent, "name": name})
	req := httptest.NewRequest("POST", "/api/fs/mkdir", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s := &Server{}
	s.fsMkdir(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 && rec.Header().Get("Content-Type") == "application/json" {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

func TestFsMkdir_Success0681(t *testing.T) {
	root := withMkdirFixture0681(t)
	rec, out := callFsMkdir0681(t, "/vol1/media", "新建文件夹")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200 得到 %d: %s", rec.Code, rec.Body.String())
	}
	if out["path"] != "/vol1/media/新建文件夹" {
		t.Fatalf("path = %v", out["path"])
	}
	info, err := os.Stat(filepath.Join(root, "vol1", "media", "新建文件夹"))
	if err != nil || !info.IsDir() {
		t.Fatalf("目录未创建: %v", err)
	}
	if info.Mode().Perm()&0o700 != 0o700 {
		t.Errorf("目录权限应含用户 rwx，实际 %v", info.Mode().Perm())
	}
	// 去首尾空白后作为名称（单段中文与内部空格保留）
	rec, out = callFsMkdir0681(t, "/vol1", "  我的 相册  ")
	if rec.Code != http.StatusOK || out["path"] != "/vol1/我的 相册" {
		t.Fatalf("trim 后创建失败: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "vol1", "我的 相册")); err != nil {
		t.Fatalf("trim 后目录缺失: %v", err)
	}
}

func TestFsMkdir_ParentErrors0681(t *testing.T) {
	root := withMkdirFixture0681(t)
	cases := []struct {
		parent string
		code   int
	}{
		{"/", http.StatusBadRequest},
		{"", http.StatusBadRequest},
		{"vol1/media", http.StatusBadRequest},
		{"/vol1/../vol1/media", http.StatusBadRequest},
		{"/vol1/nope", http.StatusNotFound},
		{"/vol1/media/a.json", http.StatusBadRequest}, // 文件不是目录
		{"/vol1/docker", http.StatusBadRequest},       // 首层系统目录不可浏览
	}
	for _, c := range cases {
		rec, _ := callFsMkdir0681(t, c.parent, "okdir")
		if rec.Code != c.code {
			t.Errorf("parent=%q 期望 %d 得到 %d: %s", c.parent, c.code, rec.Code, rec.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "okdir")); err == nil {
		t.Error("非法 parent 不得在卷外创建目录")
	}
}

func TestFsMkdir_SymlinkParentEscapeRejected0681(t *testing.T) {
	root := withMkdirFixture0681(t)
	for _, parent := range []string{"/vol1/escape", "/vol1/media/link.json"} {
		rec, _ := callFsMkdir0681(t, parent, "evil")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("symlink parent=%q 期望 400 得到 %d: %s", parent, rec.Code, rec.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "outside", "evil")); err == nil {
		t.Fatal("符号链接逃逸：卷外被创建了目录")
	}
	// 卷内正常符号链接目录仍不允许跳出本身？escape 已在上方；再确认普通目录可写
	rec, _ := callFsMkdir0681(t, "/vol1/media/sub", "ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("普通子目录应可创建: %d %s", rec.Code, rec.Body.String())
	}
}

func TestFsMkdir_InvalidNames0681(t *testing.T) {
	root := withMkdirFixture0681(t)
	bad := []string{
		"", "   ", "a/b", `a\b`, ".", "..", ".hidden",
		"bad\x00name", "bad\nname", "bad\x7fname", strings.Repeat("长", 129),
	}
	for _, name := range bad {
		rec, _ := callFsMkdir0681(t, "/vol1/media", name)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("name=%q 期望 400 得到 %d: %s", name, rec.Code, rec.Body.String())
		}
	}
	// 首层限制（docker / _* / @app*）：即使 fsMkdir 自身名称校验通过，也必须被
	// ParseUserVolumePath / checkVolumeFirstLevel 拦下（docker 已存在应仍返回 400 而非 409）。
	for _, name := range []string{"docker", "_sys_new", "@appdata_new"} {
		rec, _ := callFsMkdir0681(t, "/vol1", name)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("首层非法 name=%q 期望 400 得到 %d: %s", name, rec.Code, rec.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "vol1", "_sys_new")); err == nil {
		t.Error("首层 _ 开头目录不得被创建")
	}
	if _, err := os.Stat(filepath.Join(root, "vol1", "@appdata_new")); err == nil {
		t.Error("首层 @app 目录不得被创建")
	}
	// 允许 @appshare（白名单例外）；已存在 → 409 证明通过了首层校验
	rec, _ := callFsMkdir0681(t, "/vol1", "@appshare")
	if rec.Code != http.StatusConflict {
		t.Errorf("@appshare 已存在应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFsMkdir_Conflict0681(t *testing.T) {
	root := withMkdirFixture0681(t)
	rec, _ := callFsMkdir0681(t, "/vol1/media", "dup")
	if rec.Code != http.StatusOK {
		t.Fatalf("首次创建失败: %d %s", rec.Code, rec.Body.String())
	}
	rec, out := callFsMkdir0681(t, "/vol1/media", "dup")
	if rec.Code != http.StatusConflict {
		t.Fatalf("重名目录应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "已存在") {
		t.Errorf("409 文案应明确提示已存在: %v", out)
	}
	// 同名文件也冲突
	if err := os.WriteFile(filepath.Join(root, "vol1", "media", "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, _ = callFsMkdir0681(t, "/vol1/media", "file.txt")
	if rec.Code != http.StatusConflict {
		t.Fatalf("同名文件应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 已存在的符号链接同样 409（不跟随写穿）
	rec, _ = callFsMkdir0681(t, "/vol1/media", "link.json")
	if rec.Code != http.StatusConflict {
		t.Fatalf("同名符号链接应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
}
