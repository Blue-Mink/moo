package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestFsMkdirParentBoundaries0681Blind(t *testing.T) {
	root := withMkdirFixture0681(t)
	badParents := []string{
		"/vol1/media/",         // 尾斜杠：非规范路径
		"/vol1/media//sub",     // 重复斜杠
		"/vol1/./media",        // .
		"/vol1/media/../media", // ..
		"/vol1/media/..",
		"/vol1/.git", // 隐藏首层
		"/vol1/_sys", // 系统首层
		"/vol1/@appdata",
		"vol1/media", // 非绝对
		"/vol2",      // 卷根：应允许？见下（实际允许）
	}
	for _, p := range badParents {
		if p == "/vol2" {
			continue
		}
		rec, _ := callFsMkdir0681(t, p, "should-not-exist")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("parent=%q 期望 400 得到 %d: %s", p, rec.Code, rec.Body.String())
		}
	}
	// 带首尾空白的 parent 会被 TrimSpace 后正常创建
	rec, out := callFsMkdir0681(t, "  /vol1/media  ", "trim-parent")
	if rec.Code != http.StatusOK || out["path"] != "/vol1/media/trim-parent" {
		t.Fatalf("带空白 parent 应成功: %d %s", rec.Code, rec.Body.String())
	}
	// 卷根 /vol2 允许（非根 /），创建首层目录
	rec, out = callFsMkdir0681(t, "/vol2", "newtop")
	if rec.Code != http.StatusOK || out["path"] != "/vol2/newtop" {
		t.Fatalf("卷根下创建失败: %d %s", rec.Code, rec.Body.String())
	}
	if info, err := os.Stat(filepath.Join(root, "vol2", "newtop")); err != nil || !info.IsDir() {
		t.Fatalf("卷根目录未落盘: %v", err)
	}
	// parent 为普通文件
	rec, _ = callFsMkdir0681(t, "/vol1/media/b.txt", "x")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("parent 为文件应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// parent 含 NUL
	rec, _ = callFsMkdir0681(t, "/vol1/media\x00x", "x")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("parent 含 NUL 应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 失败路径不得在卷外/卷内留下目录
	if _, err := os.Stat(filepath.Join(root, "vol1", "media", "should-not-exist")); err == nil {
		t.Error("非法 parent 不应创建目录")
	}
}

func TestFsMkdirNameBoundaries0681Blind(t *testing.T) {
	root := withMkdirFixture0681(t)
	okNames := []string{
		"  ok-name  ",
		"相册 2026",
		"📷相册",
		"e\u0301",
		strings.Repeat("a", 128),
		strings.Repeat("长", 80), // 240 字节 ≤ 255
	}
	for i, n := range okNames {
		rec, out := callFsMkdir0681(t, "/vol1/media", n)
		if rec.Code != http.StatusOK {
			t.Errorf("ok name[%d]=%q 期望 200 得到 %d: %s", i, n, rec.Code, rec.Body.String())
			continue
		}
		wantName := strings.TrimSpace(n)
		wantPath := "/vol1/media/" + wantName
		if out["path"] != wantPath {
			t.Errorf("name=%q path=%v 期望 %s", n, out["path"], wantPath)
		}
		info, err := os.Stat(filepath.Join(root, "vol1", "media", wantName))
		if err != nil || !info.IsDir() {
			t.Errorf("name=%q 目录未落盘: %v", n, err)
		}
	}
	badNames := []string{
		strings.Repeat("a", 129),
		strings.Repeat("长", 86),  // 258 字节 > 255（即使 rune 数 ≤128）
		strings.Repeat("长", 128), // 384 字节
		"a\x01b", "a\tb", "a\x1fb", "a\x7fb", "a\u0085b",
		"a/b", `a\b`, ".", "..", ".hidden", "a\x00b",
	}
	for _, n := range badNames {
		rec, _ := callFsMkdir0681(t, "/vol1/media", n)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad name=%q 期望 400 得到 %d: %s", n, rec.Code, rec.Body.String())
		}
	}
	// 返回路径与实际目录一致（抽查一个）
	rec, out := callFsMkdir0681(t, "/vol1/media", "一致路径")
	if rec.Code != http.StatusOK {
		t.Fatalf("创建失败: %d %s", rec.Code, rec.Body.String())
	}
	p := out["path"].(string)
	info, err := os.Stat(filepath.Join(root, strings.TrimPrefix(p, "/")))
	if err != nil || !info.IsDir() {
		t.Fatalf("返回 path=%q 与实际目录不一致: %v", p, err)
	}
	perm := info.Mode().Perm()
	if perm&0o700 != 0o700 || perm&0o002 != 0 || perm&^0o755 != 0 {
		t.Errorf("创建后 mode 异常: %o", perm)
	}
}

func TestFsMkdirExistingFileSymlink0681Blind(t *testing.T) {
	root := withMkdirFixture0681(t)
	// 同名普通文件 → 409，且原文件内容不变
	rec, _ := callFsMkdir0681(t, "/vol1/media", "b.txt")
	if rec.Code != http.StatusConflict {
		t.Fatalf("同名文件应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if b, err := os.ReadFile(filepath.Join(root, "vol1", "media", "b.txt")); err != nil || string(b) != "x" {
		t.Fatalf("原文件被改动: %q err=%v", b, err)
	}
	// 同名目录 → 409
	rec, _ = callFsMkdir0681(t, "/vol1/media", "sub")
	if rec.Code != http.StatusConflict {
		t.Fatalf("同名目录应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 同名符号链接 → 409 且不写穿到目标
	rec, _ = callFsMkdir0681(t, "/vol1/media", "link.json")
	if rec.Code != http.StatusConflict {
		t.Fatalf("同名符号链接应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if b, err := os.ReadFile(filepath.Join(root, "outside", "secret.json")); err != nil || string(b) != "{}" {
		t.Fatalf("符号链接目标被改动: %q err=%v", b, err)
	}

	// 卷内符号链接目录：逻辑路径返回，实际落在解析后的真实父目录
	alias := filepath.Join(root, "vol1", "media", "alias")
	if err := os.Symlink(filepath.Join(root, "vol1", "media", "sub"), alias); err != nil {
		t.Fatal(err)
	}
	rec, out := callFsMkdir0681(t, "/vol1/media/alias", "via-link")
	if rec.Code != http.StatusOK {
		t.Fatalf("卷内符号链接目录应允许创建，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if out["path"] != "/vol1/media/alias/via-link" {
		t.Fatalf("逻辑返回路径不符: %v", out["path"])
	}
	if info, err := os.Stat(filepath.Join(root, "vol1", "media", "sub", "via-link")); err != nil || !info.IsDir() {
		t.Fatalf("实际目录未落在解析后的父目录: %v", err)
	}

	// 符号链接指向首层受限目录（docker）→ 必须拒绝
	badLink := filepath.Join(root, "vol1", "media", "link-docker")
	if err := os.Symlink(filepath.Join(root, "vol1", "docker"), badLink); err != nil {
		t.Fatal(err)
	}
	rec, _ = callFsMkdir0681(t, "/vol1/media/link-docker", "evil")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("符号链接指向 docker 应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "vol1", "docker", "evil")); err == nil {
		t.Fatal("符号链接指向受限目录仍被写入")
	}
}

func TestFsMkdirConcurrentSameName0681Blind(t *testing.T) {
	root := withMkdirFixture0681(t)
	const n = 8
	body, _ := json.Marshal(map[string]any{"parent": "/vol1/media", "name": "race-dir"})
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/fs/mkdir", bytes.NewReader(body))
			rec := httptest.NewRecorder()
			s := &Server{}
			s.fsMkdir(rec, req)
			codes <- rec.Code
		}()
	}
	wg.Wait()
	close(codes)
	ok, conflict, other := 0, 0, 0
	for c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
			conflict++
		default:
			other++
			t.Errorf("并发创建出现非预期状态码 %d", c)
		}
	}
	if ok != 1 || conflict != n-1 {
		t.Fatalf("并发同名应恰好 1 成功 %d 冲突，实际 ok=%d conflict=%d other=%d", n-1, ok, conflict, other)
	}
	if info, err := os.Stat(filepath.Join(root, "vol1", "media", "race-dir")); err != nil || !info.IsDir() {
		t.Fatalf("并发创建后目录缺失: %v", err)
	}
}

func TestFsMkdirReadOnlyParent0681Blind(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Log("以 root 运行，chmod 0555 不生效，只读权限分支无法在单测中模拟（生产由 ErrPermission → 500 权限不足 覆盖）")
		return
	}
	root := withMkdirFixture0681(t)
	dir := filepath.Join(root, "vol1", "media", "sub")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	rec, out := callFsMkdir0681(t, "/vol1/media/sub", "denied")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("只读父目录应 500，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "权限不足") {
		t.Errorf("文案应提示权限不足: %v", out)
	}
}

func TestFsMkdirBrowseRegression0681Blind(t *testing.T) {
	root := withMkdirFixture0681(t)
	rec, out := callFsMkdir0681(t, "/vol1/media", "新建相册")
	if rec.Code != http.StatusOK {
		t.Fatalf("创建失败: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "vol1", "media", "新建相册")); err != nil {
		t.Fatalf("目录未落盘: %v", err)
	}
	s := &Server{}
	req := httptest.NewRequest("GET", "/api/fs/browse?path=/vol1/media", nil)
	brec := httptest.NewRecorder()
	s.fsBrowse(brec, req)
	if brec.Code != http.StatusOK {
		t.Fatalf("browse 失败: %d %s", brec.Code, brec.Body.String())
	}
	var resp fsBrowseResponse
	if err := json.Unmarshal(brec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析 browse 响应失败: %v", err)
	}
	found := false
	for _, e := range resp.Entries {
		if e.Name == "新建相册" && e.Type == "dir" && e.Path == "/vol1/media/新建相册" {
			found = true
		}
		if strings.HasPrefix(e.Name, ".") {
			t.Errorf("browse 不应列出隐藏项: %s", e.Name)
		}
	}
	if !found {
		t.Fatalf("新建目录未出现在 browse 列表: %+v", resp.Entries)
	}
	_ = out
}

func TestFsMkdirFirstLevelGuard0681Blind(t *testing.T) {
	root := withMkdirFixture0681(t)
	for _, name := range []string{"docker", "_sys_new", "@appdata_new", "@appfoo", ".hidden-new"} {
		rec, _ := callFsMkdir0681(t, "/vol1", name)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("首层受限 name=%q 期望 400 得到 %d: %s", name, rec.Code, rec.Body.String())
		}
	}
	for _, p := range []string{filepath.Join(root, "vol1", "_sys_new"), filepath.Join(root, "vol1", "@appdata_new"), filepath.Join(root, "vol1", "@appfoo")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("受限首层目录被创建: %s", p)
		}
	}
	// 允许 @appshare（已存在 → 409 证明通过首层校验），但不得被覆盖
	rec, _ := callFsMkdir0681(t, "/vol1", "@appshare")
	if rec.Code != http.StatusConflict {
		t.Fatalf("@appshare 已存在应 409，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if info, err := os.Stat(filepath.Join(root, "vol1", "@appshare")); err != nil || !info.IsDir() {
		t.Fatalf("@appshare 状态异常: %v", err)
	}
}

func TestValidateMkdirNameDirect0681Blind(t *testing.T) {
	// JSON 解码会把非法 UTF-8 替换为 U+FFFD，因此直接调用才能覆盖该分支
	if _, err := validateMkdirName(string([]byte{0xff, 0xfe})); err == nil {
		t.Error("非法 UTF-8 应被拒绝")
	}
	if _, err := validateMkdirName("  "); err == nil {
		t.Error("纯空白应被拒绝")
	}
	for _, n := range []string{".", "..", ".hidden", "a/b", `a\b`, "a\x00b", "a\nb"} {
		if _, err := validateMkdirName(n); err == nil {
			t.Errorf("非法名 %q 应被拒绝", n)
		}
	}
	for _, n := range []string{"ok", "  trim  ", "中文 名", "e\u0301", "a-b_c.d"} {
		got, err := validateMkdirName(n)
		if err != nil {
			t.Errorf("合法名 %q 被拒绝: %v", n, err)
			continue
		}
		if got != strings.TrimSpace(n) {
			t.Errorf("validateMkdirName(%q)=%q 期望 %q", n, got, strings.TrimSpace(n))
		}
	}
}
