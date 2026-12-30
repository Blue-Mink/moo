package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Issue #49：octop 不能把 octop-native 的包当成自己的候选（反之亦然）。
func TestFilterCandidatesNoSubstringCollision_0279(t *testing.T) {
	native := discoveredApp{Name: "Octop-fnos-native-arm64-1.0.3b4.fpk", Version: "1.0.3", FromRepo: true}
	octop := discoveredApp{Name: "octop_1.0.400_x86.fpk", Version: "1.0.400", VersionFromTag: true}
	items := []discoveredApp{native, octop}

	got := filterCandidatesForAppCurrent(items, "octop", []string{"octop_1.0.400_x86.fpk"})
	if len(got) != 1 || got[0].Name != octop.Name {
		t.Fatalf("octop 候选中混入了 native: %+v", got)
	}
	got = filterCandidatesForAppCurrent(items, "octop-native", []string{native.Name})
	if len(got) != 1 || got[0].Name != native.Name {
		t.Fatalf("octop-native 候选筛选错误: %+v", got)
	}
	// 没有当前文件名时，appname 精确族也要能挡住子串误命中。
	got = filterCandidatesForAppCurrent(items, "octop", nil)
	if len(got) != 1 || got[0].Name != octop.Name {
		t.Fatalf("无当前文件名时仍应排除子串误命中: %+v", got)
	}
	got = filterCandidatesForAppCurrent(items, "octop-native", nil)
	if len(got) != 1 || got[0].Name != native.Name {
		t.Fatalf("无当前文件名时 octop-native 应按多段 token 命中自身: %+v", got)
	}
	// 数字开头的应用名不能被版本清洗吃掉（9router 是真实应用）。
	if k := assetFamilyKey("9router-0.5.55-x86.fpk"); k != "9router" {
		t.Fatalf("9router family = %q", k)
	}
	if k := assetFamilyKey("Octop-fnos-native-arm64-1.0.3b4.fpk"); k != "octopfnosnative" {
		t.Fatalf("octop-native family = %q", k)
	}
}

func TestFilterCandidatesUpToDate_0279(t *testing.T) {
	ia := &indexedApp{
		Appname: "octop-native",
		appEntry: appEntry{
			Version:     "1.0.304",
			DownloadURL: "https://example.com/dl/Octop-fnos-native-arm64-1.0.3b4.fpk",
			Sha256:      "abc",
		},
	}
	items := []discoveredApp{
		{Name: "Octop-fnos-native-arm64-1.0.3b4.fpk", Version: "1.0.3", FromRepo: true},
		{Name: "octop-native-1.0.304-x86.fpk", Version: "1.0.304", VersionFromTag: true},
		{Name: "octop-native-1.0.305-x86.fpk", Version: "1.0.305", VersionFromTag: true},
		{Name: "other-2.0.fpk", Version: "2.0", VersionFromTag: true, Sha256: "abc"},
		{Name: "octop-native-1.0.304-changed.fpk", Version: "1.0.304", VersionFromTag: true, Sha256: "def"},
		{Name: "octop-native-1.0.304-arm.fpk", Version: "1.0.304", VersionFromTag: true, Sha256: "arm"},
		{Name: "octop-native-1.0.303-x86.fpk", Version: "1.0.303", VersionFromTag: true, Sha256: "old"},
		{Name: "Octop-fnos-native-arm64-1.0.3b5.fpk", Version: "1.0.3", FromRepo: true},
	}
	keep, latest := filterCandidatesUpToDate(items, ia)
	if latest != "2.0" {
		t.Fatalf("knownLatest = %q, want 2.0", latest)
	}
	names := map[string]bool{}
	for _, d := range keep {
		names[d.Name] = true
	}
	if names["Octop-fnos-native-arm64-1.0.3b4.fpk"] {
		t.Fatal("当前同名包不应再下载")
	}
	if names["octop-native-1.0.304-x86.fpk"] {
		t.Fatal("release 同版本不应再下载")
	}
	if !names["octop-native-1.0.305-x86.fpk"] {
		t.Fatal("release 更高版本应保留")
	}
	if names["other-2.0.fpk"] {
		t.Fatal("同 sha256 不应再下载")
	}
	if !names["Octop-fnos-native-arm64-1.0.3b5.fpk"] {
		t.Fatal("仓库文件名版本不可靠，文件名变了应保留待验")
	}
	for _, n := range []string{"octop-native-1.0.304-changed.fpk", "octop-native-1.0.304-arm.fpk", "octop-native-1.0.303-x86.fpk"} {
		if names[n] {
			t.Fatalf("同版本/旧版本（含另一架构）不应下载: %s", n)
		}
	}
}

func TestCheckUpdateSkipsDownloadWhenUnchanged_0279(t *testing.T) {
	var dlHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/acme/app/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"tag_name": "v1.0.304", "body": "notes", "published_at": "2026-01-01T00:00:00Z",
				"assets": []map[string]any{{"name": "Octop-fnos-native-arm64-1.0.3b4.fpk", "browser_download_url": "http://" + r.Host + "/dl/Octop-fnos-native-arm64-1.0.3b4.fpk", "size": 100}},
			}})
		case r.URL.Path == "/repos/acme/app":
			_, _ = w.Write([]byte(`{"default_branch":"main","private":false}`))
		case strings.HasPrefix(r.URL.Path, "/repos/acme/app/git/trees/"):
			_, _ = w.Write([]byte(`{"truncated":false,"tree":[]}`))
		default:
			atomic.AddInt32(&dlHits, 1)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := ghAPIBase
	ghAPIBase = srv.URL
	defer func() { ghAPIBase = old }()

	c := &companion{idx: newIndex(filepath.Join(t.TempDir(), "index.json")), httpc: srv.Client(), hosted: map[string][]byte{}}
	ia := &indexedApp{Appname: "octop-native", Source: "https://github.com/acme/app",
		appEntry: appEntry{Version: "1.0.304", DownloadURL: srv.URL + "/dl/Octop-fnos-native-arm64-1.0.3b4.fpk"}}
	if err := c.idx.upsert(ia); err != nil {
		t.Fatal(err)
	}
	res, err := c.checkAppUpdateCoreCachedGen(context.Background(), ia, nil, c.idx.generation())
	if err != nil {
		t.Fatalf("check update: %v", err)
	}
	if res.updated || res.message != "已是最新" {
		t.Fatalf("应直接判已是最新，得到 %+v", res)
	}
	if got := atomic.LoadInt32(&dlHits); got != 0 {
		t.Fatalf("版本未变仍发生 %d 次下载请求", got)
	}
}
