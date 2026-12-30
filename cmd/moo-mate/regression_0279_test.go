package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAssetFamilyStableAcrossVersions_0279(t *testing.T) {
	cases := map[string]string{
		"yochacha-1.0.3-fnos-amd64.fpk":       "yochachafnos",
		"yochacha-1.0.4-fnos-arm64.fpk":       "yochachafnos",
		"yochacha-fnos-amd64-1.0.5.fpk":       "yochachafnos",
		"Octop-fnos-native-arm64-1.0.3b4.fpk": "octopfnosnative",
		"Octop-fnos-native-arm64-1.0.3b5.fpk": "octopfnosnative",
		"com.dustinky.qwenpaw_v2.3.0.fpk":     "comdustinkyqwenpaw",
		"com.dustinky.qwenpaw_v2.4.0.fpk":     "comdustinkyqwenpaw",
		"9router-0.5.55-x86.fpk":              "9router",
		"9router-0.5.56-arm.fpk":              "9router",
		"dpanel-fygo-amd64.fpk":               "dpanelfygo",
		"dpanel-fygo-arm64.fpk":               "dpanelfygo",
		"cloud-sync-3.5.0.fpk":                "cloudsync",
		"fan-control-1.1.5.fpk":               "fancontrol",
	}
	for name, want := range cases {
		if got := assetFamilyKey(name); got != want {
			t.Fatalf("assetFamilyKey(%q)=%q, want %q", name, got, want)
		}
	}
}

func TestFilterCandidatesCatchesRenamedFamily_0279(t *testing.T) {
	cur := "Octop-fnos-native-arm64-1.0.3b4.fpk"
	items := []discoveredApp{
		{Name: cur, Version: "1.0.3", FromRepo: true},
		{Name: "octop-native-1.0.305-x86.fpk", Version: "1.0.305", VersionFromTag: true},
		{Name: "octop-1.0.400-x86.fpk", Version: "1.0.400", VersionFromTag: true},
	}
	got := filterCandidatesForAppCurrent(items, "octop-native", []string{cur})
	if len(got) != 2 {
		t.Fatalf("改名后的新版应保留且排除 octop，得到 %+v", got)
	}
	for _, d := range got {
		if d.Name == "octop-1.0.400-x86.fpk" {
			t.Fatalf("混入 octop 包: %+v", got)
		}
	}
}

func TestFilterCandidatesKeepsNewVersionWithMiddleVersion_0279(t *testing.T) {
	cur := "yochacha-1.0.3-fnos-amd64.fpk"
	items := []discoveredApp{
		{Name: cur, Version: "1.0.3", VersionFromTag: true},
		{Name: "yochacha-1.0.4-fnos-amd64.fpk", Version: "1.0.4", VersionFromTag: true},
		{Name: "decoy-1.0.4-amd64.fpk", Version: "1.0.4", VersionFromTag: true},
	}
	got := filterCandidatesForAppCurrent(items, "yochacha", []string{cur, "yochacha-1.0.3-fnos-arm64.fpk"})
	if len(got) != 2 {
		t.Fatalf("应保留当前+新版且排除 decoy，得到 %+v", got)
	}
	for _, d := range got {
		if strings.Contains(d.Name, "decoy") {
			t.Fatalf("混入其他应用: %+v", got)
		}
	}
}

func fakeGHBase(t *testing.T, rels func(host string) any, tree string, dl func(http.ResponseWriter, *http.Request)) (*httptest.Server, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/acme/app/releases"):
			_ = json.NewEncoder(w).Encode(rels(r.Host))
		case r.URL.Path == "/repos/acme/app":
			_, _ = w.Write([]byte(`{"default_branch":"main","private":false}`))
		case strings.HasPrefix(r.URL.Path, "/repos/acme/app/git/trees/"):
			_, _ = w.Write([]byte(tree))
		default:
			if dl != nil {
				dl(w, r)
				return
			}
			http.NotFound(w, r)
		}
	}))
	old := ghAPIBase
	ghAPIBase = srv.URL
	return srv, func() { ghAPIBase = old; srv.Close() }
}

func newTestCompanion(t *testing.T, srv *httptest.Server, ia *indexedApp) *companion {
	t.Helper()
	base := t.TempDir()
	c := &companion{idx: newIndex(filepath.Join(base, "index.json")), httpc: srv.Client(), hosted: map[string][]byte{}, bootDir: base}
	if err := c.idx.upsert(ia); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheckUpdateSkipsOldAndOtherArch_0279(t *testing.T) {
	curSha, armSha, oldSha := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	var hits int32
	srv, cleanup := fakeGHBase(t, func(host string) any {
		return []map[string]any{
			{"tag_name": "v1.0.304", "body": "n", "published_at": "2026-01-01T00:00:00Z", "assets": []map[string]any{
				{"name": "octop-native-1.0.304-x86.fpk", "browser_download_url": "http://" + host + "/dl/octop-native-1.0.304-x86.fpk", "size": 100, "digest": "sha256:" + curSha},
				{"name": "octop-native-1.0.304-arm.fpk", "browser_download_url": "http://" + host + "/dl/octop-native-1.0.304-arm.fpk", "size": 100, "digest": "sha256:" + armSha},
			}},
			{"tag_name": "v1.0.303", "body": "old", "published_at": "2025-01-01T00:00:00Z", "assets": []map[string]any{
				{"name": "octop-native-1.0.303-x86.fpk", "browser_download_url": "http://" + host + "/dl/octop-native-1.0.303-x86.fpk", "size": 100, "digest": "sha256:" + oldSha},
			}},
		}
	}, `{"truncated":false,"tree":[]}`, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		http.NotFound(w, r)
	})
	defer cleanup()
	ia := &indexedApp{Appname: "octop-native", Source: "https://github.com/acme/app", appEntry: appEntry{
		Version: "1.0.304", DownloadURL: srv.URL + "/dl/octop-native-1.0.304-x86.fpk", Sha256: curSha,
	}}
	c := newTestCompanion(t, srv, ia)
	res, err := c.checkAppUpdateCoreCachedGen(context.Background(), ia, nil, c.idx.generation())
	if err != nil {
		t.Fatal(err)
	}
	if res.updated || res.to != "1.0.304" {
		t.Fatalf("应判已最新且不回传更高 tag: %+v", res)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Fatalf("旧版/另一架构不应下载，实际 %d 次", got)
	}
}

func TestCheckUpdatePhantomLatestNotReported_0279(t *testing.T) {
	sha := strings.Repeat("d", 64)
	var hits int32
	srv, cleanup := fakeGHBase(t, func(host string) any {
		return []map[string]any{{
			"tag_name": "v2.0.0", "body": "n", "published_at": "2026-01-01T00:00:00Z",
			"assets": []map[string]any{{"name": "app-2.0.0-x86.fpk", "browser_download_url": "http://" + host + "/dl/app-2.0.0-x86.fpk", "size": 100, "digest": "sha256:" + sha}},
		}}
	}, `{"truncated":false,"tree":[]}`, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		http.NotFound(w, r)
	})
	defer cleanup()
	ia := &indexedApp{Appname: "app", Source: "https://github.com/acme/app", appEntry: appEntry{
		Version: "1.0.0", DownloadURL: srv.URL + "/dl/app-1.0.0-x86.fpk", Sha256: sha,
	}}
	c := newTestCompanion(t, srv, ia)
	res, err := c.checkAppUpdateCoreCachedGen(context.Background(), ia, nil, c.idx.generation())
	if err != nil {
		t.Fatal(err)
	}
	if res.updated || res.to != "1.0.0" || res.from != "1.0.0" {
		t.Fatalf("摘要相同跳过时不应回传更高 latest: %+v", res)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("同摘要不应下载")
	}
}

func TestCheckUpdateDownloadsOnlyNewVersion_0279(t *testing.T) {
	fpk := makeTestTarGz(t, map[string][]byte{
		"manifest": []byte("appname = octop-native\nversion = 1.0.305\n"),
	})
	var curHits, newHits int32
	srv, cleanup := fakeGHBase(t, func(host string) any {
		return []map[string]any{
			{"tag_name": "v1.0.304", "body": "cur", "assets": []map[string]any{
				{"name": "octop-native-1.0.304-x86.fpk", "browser_download_url": "http://" + host + "/dl/cur.fpk", "size": 100},
			}},
			{"tag_name": "v1.0.305", "body": "new", "assets": []map[string]any{
				{"name": "octop-native-1.0.305-x86.fpk", "browser_download_url": "http://" + host + "/dl/new.fpk", "size": int64(len(fpk))},
			}},
		}
	}, `{"truncated":false,"tree":[]}`, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl/cur.fpk" {
			atomic.AddInt32(&curHits, 1)
			http.NotFound(w, r)
			return
		}
		if r.URL.Path != "/dl/new.fpk" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&newHits, 1)
		_, _ = w.Write(fpk)
	})
	defer cleanup()
	ia := &indexedApp{Appname: "octop-native", Source: "https://github.com/acme/app", appEntry: appEntry{
		Version: "1.0.304", DownloadURL: srv.URL + "/dl/cur.fpk",
	}}
	c := newTestCompanion(t, srv, ia)
	res, err := c.checkAppUpdateCoreCachedGen(context.Background(), ia, nil, c.idx.generation())
	if err != nil {
		t.Fatal(err)
	}
	if !res.updated || res.from != "1.0.304" || res.to != "1.0.305" {
		t.Fatalf("应更新到 1.0.305: %+v", res)
	}
	if atomic.LoadInt32(&curHits) != 0 || atomic.LoadInt32(&newHits) != 1 {
		t.Fatalf("下载次数旧=%d 新=%d, want 0/1", curHits, newHits)
	}
}

func TestInspectCacheChargesFailedBytes_0279(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write(bytes.Repeat([]byte("x"), 64))
	}))
	defer srv.Close()
	c := &companion{httpc: srv.Client()}
	cache := newInspectCache()
	cache.budget = 100
	_, err := c.downloadAndInspectCached(context.Background(), discoveredApp{Name: "bad1.fpk", DownloadURL: srv.URL + "/bad1.fpk"}, cache)
	if err == nil || errors.Is(err, errInspectBudget) {
		t.Fatalf("坏包应报解析错误而非预算错误: %v", err)
	}
	if cache.used != 64 {
		t.Fatalf("失败下载应记账 64B，实际 used=%d", cache.used)
	}
	_, err = c.downloadAndInspectCached(context.Background(), discoveredApp{Name: "bad2.fpk", DownloadURL: srv.URL + "/bad2.fpk", Size: 50}, cache)
	if !errors.Is(err, errInspectBudget) {
		t.Fatalf("剩余预算不足应拒绝，err=%v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("超预算仍下载: hits=%d", got)
	}
}

func TestInspectCacheLimitsUnknownSize_0279(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write(bytes.Repeat([]byte("y"), 200))
	}))
	defer srv.Close()
	c := &companion{httpc: srv.Client()}
	cache := newInspectCache()
	cache.budget = 10
	_, err := c.downloadAndInspectCached(context.Background(), discoveredApp{Name: "unknown.fpk", DownloadURL: srv.URL + "/u.fpk"}, cache)
	if err == nil {
		t.Fatal("截断内容应解析失败")
	}
	if cache.used != 10 {
		t.Fatalf("未知大小也必须按剩余预算截断，used=%d", cache.used)
	}
	_, err = c.downloadAndInspectCached(context.Background(), discoveredApp{Name: "next.fpk", DownloadURL: srv.URL + "/next.fpk"}, cache)
	if !errors.Is(err, errInspectBudget) {
		t.Fatalf("预算用尽应拒绝下一包: %v", err)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("预算用尽后仍下载: hits=%d", hits)
	}
}

func TestInspectCacheSuccessAndFailureKeys_0279(t *testing.T) {
	fpk := makeTestTarGz(t, map[string][]byte{"manifest": []byte("appname = demo\nversion = 1.0.0\n")})
	meta, err := inspectFPK(bytes.NewReader(fpk))
	if err != nil {
		t.Fatal(err)
	}
	var badHit, goodHit int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad.fpk" {
			atomic.AddInt32(&badHit, 1)
			http.Error(w, "nope", http.StatusBadGateway)
			return
		}
		atomic.AddInt32(&goodHit, 1)
		_, _ = w.Write(fpk)
	}))
	defer srv.Close()
	c := &companion{httpc: srv.Client()}
	cache := newInspectCache()
	bad := discoveredApp{Name: "bad.fpk", DownloadURL: srv.URL + "/bad.fpk", Sha256: strings.Repeat("E", 64)}
	for i := 0; i < 2; i++ {
		if _, err := c.downloadAndInspectCached(context.Background(), bad, cache); err == nil {
			t.Fatal("应失败")
		}
	}
	if atomic.LoadInt32(&badHit) != 1 {
		t.Fatalf("同 URL 失败应只请求一次，实际 %d", badHit)
	}
	// 不同 URL 但同 sha（大写）→ 成功缓存应按大小写不敏感 sha 命中，且成功包记账。
	for i, u := range []string{"/good.fpk", "/good2.fpk"} {
		d := discoveredApp{Name: "good.fpk", DownloadURL: srv.URL + u, Sha256: strings.ToUpper(meta.Sha256)}
		got, err := c.downloadAndInspectCached(context.Background(), d, cache)
		if err != nil || got.Sha256 != meta.Sha256 {
			t.Fatalf("case %d: %v %+v", i, err, got)
		}
	}
	if atomic.LoadInt32(&goodHit) != 1 {
		t.Fatalf("成功包应缓存，实际请求 %d", goodHit)
	}
	if cache.used != meta.Size {
		t.Fatalf("成功下载记账 %d, want %d", cache.used, meta.Size)
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type trackingBody struct {
	data []byte
	read int
}

func (b *trackingBody) Read(p []byte) (int, error) {
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	b.read += n
	return n, nil
}
func (b *trackingBody) Close() error { return nil }

func TestProbeReadsOnlyOneByte_0279(t *testing.T) {
	body := &trackingBody{data: bytes.Repeat([]byte("z"), 1<<20)}
	c := &companion{httpc: &http.Client{Transport: rtFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Range") == "" {
			t.Error("探测缺少 Range 头")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header), Request: req}, nil
	})}}
	if err := c.probeCandidate(context.Background(), "https://example.com/x.fpk"); err != nil {
		t.Fatal(err)
	}
	if body.read != 1 {
		t.Fatalf("探测读取了 %d 字节，应只读 1 字节", body.read)
	}
}

func TestDownloadFallbackAfterProbeWinnerFullFails_0279(t *testing.T) {
	fpk := makeTestTarGz(t, map[string][]byte{"manifest": []byte("appname = demo\nversion = 1.0.0\n")})
	var badFull, goodFull, directFull int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, "/bad/"):
			if r.Header.Get("Range") != "" {
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(fpk[:1])
				return
			}
			atomic.AddInt32(&badFull, 1)
			_, _ = w.Write([]byte("<html>blocked by mirror</html>"))
		case strings.HasPrefix(p, "/good/"):
			if r.Header.Get("Range") != "" {
				time.Sleep(80 * time.Millisecond)
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(fpk[:1])
				return
			}
			atomic.AddInt32(&goodFull, 1)
			_, _ = w.Write(fpk)
		default:
			if r.Header.Get("Range") != "" {
				time.Sleep(150 * time.Millisecond)
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(fpk[:1])
				return
			}
			atomic.AddInt32(&directFull, 1)
			_, _ = w.Write(fpk)
		}
	}))
	defer srv.Close()
	old := githubMirrorPrefixes
	githubMirrorPrefixes = []string{srv.URL + "/bad/", srv.URL + "/good/"}
	defer func() { githubMirrorPrefixes = old }()
	raw := srv.URL + "/github.com/acme/demo/releases/download/v1/demo.fpk"
	c := &companion{httpc: srv.Client()}
	meta, err := c.downloadAndInspect(context.Background(), raw)
	if err != nil {
		t.Fatalf("回退下载失败: %v", err)
	}
	if meta.Manifest["version"] != "1.0.0" {
		t.Fatalf("manifest=%v", meta.Manifest)
	}
	if atomic.LoadInt32(&badFull) != 1 || atomic.LoadInt32(&goodFull) != 1 || atomic.LoadInt32(&directFull) != 0 {
		t.Fatalf("回退次数 bad=%d good=%d direct=%d", badFull, goodFull, directFull)
	}
}

func TestDownloadProbeUnsupportedFallsBackToFull_0279(t *testing.T) {
	fpk := makeTestTarGz(t, map[string][]byte{"manifest": []byte("appname = demo\nversion = 1.0.0\n")})
	var rangeHits, fullHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			atomic.AddInt32(&rangeHits, 1)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		atomic.AddInt32(&fullHits, 1)
		_, _ = w.Write(fpk)
	}))
	defer srv.Close()
	old := githubMirrorPrefixes
	githubMirrorPrefixes = []string{srv.URL + "/m/"}
	defer func() { githubMirrorPrefixes = old }()
	raw := srv.URL + "/github.com/acme/demo/releases/download/v1/demo.fpk"
	c := &companion{httpc: srv.Client()}
	if _, err := c.downloadAndInspect(context.Background(), raw); err != nil {
		t.Fatalf("Range 不支持时全量下载应成功: %v", err)
	}
	if atomic.LoadInt32(&rangeHits) < 2 {
		t.Fatalf("应对每个候选都做探测，rangeHits=%d", rangeHits)
	}
	if atomic.LoadInt32(&fullHits) != 1 {
		t.Fatalf("应只做一次完整下载，fullHits=%d", fullHits)
	}
}
