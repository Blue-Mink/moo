package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"moo/internal/config"
)

// 0.6.689：关于页「致谢」远端清单 thanks.md——规范化、远程命中、不可达兜底。

func TestCleanAboutThanks(t *testing.T) {
	in := "\ufeff第一段\r\n\r\n[坏链接](javascript:alert(1)) 与 [好链接](https://example.com/a)\r\n"
	got := cleanAboutThanks(in)
	if strings.Contains(got, "\r") || strings.HasPrefix(got, "\ufeff") {
		t.Fatalf("规范化未生效: %q", got)
	}
	if strings.Contains(got, "javascript:") || strings.Contains(got, "坏链接](") {
		t.Fatalf("非 http(s) 链接未降级: %q", got)
	}
	if !strings.Contains(got, "[好链接](https://example.com/a)") {
		t.Fatalf("http(s) 链接被误改: %q", got)
	}
	if !strings.Contains(got, "坏链接") {
		t.Fatalf("链接文字丢失: %q", got)
	}
	if cleanAboutThanks("  \r\n ") != "" {
		t.Fatal("空白内容应归一为空串")
	}
}

func TestAboutListsThanksRemote(t *testing.T) {
	files := map[string]string{
		"/changelog.md": "## 1.2.3\n- 修复 A\n",
		"/docs.md":      "- [文档](https://example.com/doc) — 说明\n",
		"/devdocs.md":   "- [API](https://example.com/api)\n",
		"/thanks.md":    "# 致谢\r\n\r\n感谢 [某人](https://example.com/thanks)。\r\n",
	}
	s := aboutTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	})
	snap, err := s.refreshAboutLists(context.Background())
	if err != nil {
		t.Fatalf("刷新不应失败: %v", err)
	}
	if !snap.ThanksRemote || snap.Thanks != "# 致谢\n\n感谢 [某人](https://example.com/thanks)。" {
		t.Fatalf("远程致谢未命中/未规范化: remote=%v thanks=%q", snap.ThanksRemote, snap.Thanks)
	}
}

func TestAboutListsThanksFallbackWhenDead(t *testing.T) {
	s := &Server{Version: "1.0.0", Cfg: &config.Config{
		AboutListsURL:          "http://127.0.0.1:1",
		SourceListAllowPrivate: true,
	}}
	snap, err := s.refreshAboutLists(context.Background())
	if err == nil {
		t.Fatal("全部失败应返回错误")
	}
	if snap.ThanksRemote {
		t.Fatal("远程失败不应标记 ThanksRemote")
	}
	if snap.Thanks == "" || snap.Thanks != aboutThanksFallback() {
		t.Fatalf("致谢应回落内嵌兜底文本, got %d bytes", len(snap.Thanks))
	}
	if strings.Contains(snap.Thanks, "javascript:") {
		t.Fatal("内嵌兜底不应含 javascript 链接")
	}
}

// 内嵌副本与仓库根 thanks.md 必须逐字节一致（防止改一处漏另一处）。
func TestThanksEmbeddedMatchesRepoFile(t *testing.T) {
	embedded, err := os.ReadFile("thanks_default.md")
	if err != nil {
		t.Fatalf("读内嵌副本失败: %v", err)
	}
	root, err := os.ReadFile("../../thanks.md")
	if err != nil {
		t.Fatalf("读仓库根 thanks.md 失败: %v", err)
	}
	if string(embedded) != string(root) {
		t.Fatalf("thanks_default.md 与根 thanks.md 不一致（%d vs %d 字节）", len(embedded), len(root))
	}
	if !strings.Contains(string(root), "Went0706") || !strings.Contains(string(root), "2026–2027") {
		t.Fatal("thanks.md 缺少本版致谢条目（Went0706 / 版权年份）")
	}
}

// /api/about 必须透出 thanks 与 thanks_source；远程可达时 source=remote。
func TestAboutGetThanksField(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/thanks.md" {
			_, _ = w.Write([]byte("远程致谢正文\n"))
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	t.Setenv("MOO_DATA", t.TempDir())
	s := &Server{Version: "9.9.9", Cfg: &config.Config{
		AboutListsURL:          ts.URL,
		SourceListAllowPrivate: true,
	}}
	req := httptest.NewRequest("GET", "/api/about", nil)
	rec := httptest.NewRecorder()
	s.aboutGet(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, `"thanks":"远程致谢正文`) {
		t.Fatalf("/api/about 未透出远程 thanks: %s", truncRunes(body, 300))
	}
	if !strings.Contains(body, `"thanks_source":"remote"`) {
		t.Fatalf("thanks_source 应为 remote: %s", truncRunes(body, 300))
	}
}
