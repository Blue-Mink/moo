package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDownloadSinglePathNoMirrorRace_0279(t *testing.T) {
	fpk := makeTestTarGz(t, map[string][]byte{
		"manifest": []byte("appname = demo\nversion = 1.0.0\n"),
	})
	var rangeHits, fullHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			atomic.AddInt32(&rangeHits, 1)
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(fpk[:1])
			return
		}
		atomic.AddInt32(&fullHits, 1)
		if strings.Contains(r.URL.Path, "/slow/") {
			time.Sleep(250 * time.Millisecond)
		}
		_, _ = w.Write(fpk)
	}))
	defer srv.Close()
	old := githubMirrorPrefixes
	githubMirrorPrefixes = []string{srv.URL + "/slow/", srv.URL + "/fast/"}
	defer func() { githubMirrorPrefixes = old }()

	c := &companion{httpc: srv.Client()}
	meta, err := c.downloadAndInspect(context.Background(), "https://github.com/acme/demo/releases/download/v1/demo.fpk")
	if err != nil {
		t.Fatalf("downloadAndInspect: %v", err)
	}
	if meta.Manifest["version"] != "1.0.0" {
		t.Fatalf("manifest 版本 = %q", meta.Manifest["version"])
	}
	if got := atomic.LoadInt32(&fullHits); got != 1 {
		t.Fatalf("完整下载次数 = %d, want 1（不应全镜像竞速）", got)
	}
	if atomic.LoadInt32(&rangeHits) == 0 {
		t.Fatal("没有发生轻量 Range 探测")
	}
}

func TestDownloadCachesByURLAndSha_0279(t *testing.T) {
	fpk := makeTestTarGz(t, map[string][]byte{
		"manifest": []byte("appname = demo\nversion = 1.0.0\n"),
	})
	meta, err := inspectFPK(bytes.NewReader(fpk))
	if err != nil {
		t.Fatal(err)
	}
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write(fpk)
	}))
	defer srv.Close()
	c := &companion{httpc: srv.Client()}
	cache := newInspectCache()
	d1 := discoveredApp{Name: "demo-1.0.0.fpk", DownloadURL: srv.URL + "/a.fpk"}
	d2 := discoveredApp{Name: "mirror.fpk", DownloadURL: srv.URL + "/a.fpk"}
	d3 := discoveredApp{Name: "other-name.fpk", DownloadURL: srv.URL + "/b.fpk", Sha256: meta.Sha256}
	for i, d := range []discoveredApp{d1, d2, d3} {
		got, err := c.downloadAndInspectCached(context.Background(), d, cache)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if got.Sha256 != meta.Sha256 {
			t.Fatalf("case %d sha 不符", i)
		}
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("下载次数 = %d, want 1（URL/sha256 去重）", got)
	}
}

func TestInspectCacheBudgetSkipsDownload_0279(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := &companion{httpc: srv.Client()}
	cache := newInspectCache()
	cache.budget = 10
	d := discoveredApp{Name: "big.fpk", DownloadURL: srv.URL + "/big.fpk", Size: 100}
	_, err := c.downloadAndInspectCached(context.Background(), d, cache)
	if !errors.Is(err, errInspectBudget) {
		t.Fatalf("err = %v, want errInspectBudget", err)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Fatalf("超预算仍发起下载: %d", got)
	}
}
