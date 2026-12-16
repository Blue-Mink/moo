package api

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupFsBrowseFixture0680(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "vol1", "media", "sub"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "vol1", "@appshare"), 0o755))
	for _, d := range []string{"docker", "_sys", "@appdata", ".git"} {
		must(os.MkdirAll(filepath.Join(root, "vol1", d), 0o755))
	}
	must(os.MkdirAll(filepath.Join(root, "vol2", "data"), 0o755))
	outside := filepath.Join(root, "outside")
	must(os.MkdirAll(outside, 0o755))
	must(os.WriteFile(filepath.Join(outside, "secret.json"), []byte("{}"), 0o644))
	for name, body := range map[string]string{
		"a.json": "{}", "b.txt": "x", ".hidden.json": "{}",
	} {
		must(os.WriteFile(filepath.Join(root, "vol1", "media", name), []byte(body), 0o644))
	}
	must(os.Symlink(outside, filepath.Join(root, "vol1", "escape")))
	must(os.Symlink(filepath.Join(outside, "secret.json"), filepath.Join(root, "vol1", "media", "link.json")))
	return root
}

func callFsBrowse0680(t *testing.T, path, mode, accept string) (*httptest.ResponseRecorder, fsBrowseResponse) {
	t.Helper()
	q := url.Values{}
	if path != "" {
		q.Set("path", path)
	}
	if mode != "" {
		q.Set("mode", mode)
	}
	if accept != "" {
		q.Set("accept", accept)
	}
	req := httptest.NewRequest("GET", "/api/fs/browse?"+q.Encode(), nil)
	rec := httptest.NewRecorder()
	s := &Server{}
	s.fsBrowse(rec, req)
	var out fsBrowseResponse
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

func names0680(es []fsBrowseEntry) []string {
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.Type+":"+e.Name)
	}
	return out
}

func TestFsBrowseRootAndDirs0680(t *testing.T) {
	root := setupFsBrowseFixture0680(t)
	oldRoot, oldNames := fsBrowseVolRoot, fsBrowseVolumeNames
	defer func() { fsBrowseVolRoot, fsBrowseVolumeNames = oldRoot, oldNames }()
	fsBrowseVolRoot = func(vol string) string { return filepath.Join(root, vol) }
	fsBrowseVolumeNames = func() []string { return []string{"vol1", "vol2", "vol3"} }

	rec, rootResp := callFsBrowse0680(t, "/", "", "")
	if rec.Code != 200 {
		t.Fatalf("根目录期望 200 得到 %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.Join(names0680(rootResp.Entries), ","); got != "dir:vol1,dir:vol2" {
		t.Fatalf("根目录条目=%s（vol3 不存在应跳过）", got)
	}
	if rootResp.Parent != "" {
		t.Fatalf("根 parent 应为空: %q", rootResp.Parent)
	}

	rec, resp := callFsBrowse0680(t, "/vol1", "dir", "")
	if rec.Code != 200 {
		t.Fatalf("浏览 /vol1 期望 200 得到 %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.Join(names0680(resp.Entries), ","); got != "dir:@appshare,dir:media" {
		t.Fatalf("/vol1 条目=%s（docker/_sys/@appdata/.git/escape 必须隐藏）", got)
	}
	if resp.Parent != "/" {
		t.Fatalf("/vol1 parent=%q 期望 /", resp.Parent)
	}

	rec, resp = callFsBrowse0680(t, "/vol1/media", "dir", "")
	if rec.Code != 200 {
		t.Fatalf("浏览 /vol1/media 期望 200 得到 %d", rec.Code)
	}
	if got := strings.Join(names0680(resp.Entries), ","); got != "dir:sub" {
		t.Fatalf("dir 模式仅列目录，得到 %s", got)
	}
	if resp.Parent != "/vol1" {
		t.Fatalf("parent=%q 期望 /vol1", resp.Parent)
	}
}

func TestFsBrowseFileAcceptAndSkip0680(t *testing.T) {
	root := setupFsBrowseFixture0680(t)
	oldRoot, oldNames := fsBrowseVolRoot, fsBrowseVolumeNames
	defer func() { fsBrowseVolRoot, fsBrowseVolumeNames = oldRoot, oldNames }()
	fsBrowseVolRoot = func(vol string) string { return filepath.Join(root, vol) }
	fsBrowseVolumeNames = func() []string { return []string{"vol1"} }

	rec, resp := callFsBrowse0680(t, "/vol1/media", "file", ".json")
	if rec.Code != 200 {
		t.Fatalf("文件模式期望 200 得到 %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.Join(names0680(resp.Entries), ","); got != "dir:sub,file:a.json" {
		t.Fatalf("file+.json 条目=%s（b.txt/隐藏/逃逸符号链接应跳过）", got)
	}
	rec, resp = callFsBrowse0680(t, "/vol1/media", "file", "")
	if got := strings.Join(names0680(resp.Entries), ","); got != "dir:sub,file:a.json,file:b.txt" {
		t.Fatalf("file 无 accept 条目=%s", got)
	}
	if rec.Code != 200 {
		t.Fatalf("code=%d", rec.Code)
	}
}

func TestFsBrowseRejects0680(t *testing.T) {
	root := setupFsBrowseFixture0680(t)
	oldRoot, oldNames := fsBrowseVolRoot, fsBrowseVolumeNames
	defer func() { fsBrowseVolRoot, fsBrowseVolumeNames = oldRoot, oldNames }()
	fsBrowseVolRoot = func(vol string) string { return filepath.Join(root, vol) }
	fsBrowseVolumeNames = func() []string { return []string{"vol1"} }

	bad := []struct {
		path, mode string
		code       int
	}{
		{"/vol1", "badmode", 400},
		{"/vol1/docker", "dir", 400},
		{"/vol1/_sys", "dir", 400},
		{"/vol1/@appdata", "dir", 400},
		{"/vol1/../etc", "dir", 400},
		{"/vol1/.git", "dir", 400},
		{"/vol1/escape", "dir", 400},
		{"/vol1/media/a.json", "dir", 400},
		{"/vol1/nope", "dir", 404},
		{"/vol3", "dir", 404},
	}
	for _, c := range bad {
		rec, _ := callFsBrowse0680(t, c.path, c.mode, "")
		if rec.Code != c.code {
			t.Fatalf("path=%q mode=%q 期望 %d 得到 %d body=%s", c.path, c.mode, c.code, rec.Code, rec.Body.String())
		}
	}
}
