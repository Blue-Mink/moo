package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDefaultIndexURLCandidates(t *testing.T) {
	got := defaultIndexURLCandidates(defaultMateIndexURL)
	if len(got) != 2 || got[0] != defaultMateIndexURL || got[1] != defaultMateIndexCloudURL {
		t.Fatalf("官方默认地址候选异常: %v", got)
	}
	if got := defaultIndexURLCandidates("  " + defaultMateIndexURL + " "); len(got) != 2 || got[1] != defaultMateIndexCloudURL {
		t.Fatalf("空白未清理: %v", got)
	}
	custom := "https://lists.example.com/mate-default-index.json"
	if got := defaultIndexURLCandidates(custom); len(got) != 1 || got[0] != custom {
		t.Fatalf("自定义地址不应追加云端候选: %v", got)
	}
	if got := defaultIndexURLCandidates(defaultMateIndexCloudURL); len(got) != 1 || got[0] != defaultMateIndexCloudURL {
		t.Fatalf("直接配置云端地址不应重复: %v", got)
	}
}

func TestFetchRemoteDefaultIndexCandidatesFallback(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"apps":{"cloud-only":{"appname":"cloud-only","display_name":"Cloud","version":"1.0.0"}}}`))
	}))
	defer good.Close()
	d, err := fetchRemoteDefaultIndexCandidates(context.Background(), good.Client(), []string{bad.URL, good.URL})
	if err != nil {
		t.Fatalf("第二候选应成功: %v", err)
	}
	if len(d.Apps) != 1 || d.Apps["cloud-only"] == nil {
		t.Fatalf("候选回退内容异常: %v", d.Apps)
	}
}

func TestFetchRemoteDefaultIndexCandidatesAllFail(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer bad.Close()
	if _, err := fetchRemoteDefaultIndexCandidates(context.Background(), bad.Client(), []string{bad.URL + "/a", bad.URL + "/b"}); err == nil {
		t.Fatal("全部候选失败应返回错误")
	}
}

func TestChangelogCloudFallbackCandidate(t *testing.T) {
	got := rawURLVariants(defaultMateChangelogURL)
	if len(got) != 4 || got[0] != defaultMateChangelogURL || got[2] != defaultMateChangelogCloudURL || got[3] != "https://gh-proxy.com/"+defaultMateChangelogURL {
		t.Fatalf("官方 changelog 候选链异常: %v", got)
	}
	for _, u := range got {
		if u == "" {
			t.Fatalf("候选链含空地址: %v", got)
		}
	}
	custom := "https://raw.githubusercontent.com/someone/other/main/mate-changelog.md"
	for _, u := range rawURLVariants(custom) {
		if strings.Contains(u, "dev.285098.xyz") {
			t.Fatalf("自定义地址不应追加云端候选: %v", rawURLVariants(custom))
		}
	}
	cloud := rawURLVariants(defaultMateChangelogCloudURL)
	if len(cloud) != 1 || cloud[0] != defaultMateChangelogCloudURL {
		t.Fatalf("直接配置云端地址应原样返回: %v", cloud)
	}
}
