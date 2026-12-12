package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"moo/internal/config"
)

// 0.6.663 用户实报：备份列表「下载」按钮在手机/WebView 里保存不到本地设备。
// 修复后前端改点真实同源 URL + download=1，后端必须回 octet-stream + attachment：
// application/json 会被 Android WebView 当成可渲染内容，不交给系统下载通道。
func TestDownloadBackupAttachmentHeaders0663(t *testing.T) {
	dir := t.TempDir()
	name := "moo-backup-20261211-223423.json"
	body := []byte(`{"version":"0.6.663"}`)
	if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
		t.Fatalf("写夹具失败: %v", err)
	}
	s := &Server{Cfg: &config.Config{BackupDir: dir}}

	cases := []struct {
		query  string
		wantCT string
		wantCD string
	}{
		{"?download=1", "application/octet-stream", "filename*=UTF-8''" + name},
		{"", "application/json", `attachment; filename="` + name + `"`},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/api/backups/"+name+"/download"+c.query, nil)
		req.SetPathValue("name", name)
		rec := httptest.NewRecorder()
		s.downloadBackup(rec, req)
		if rec.Code != 200 {
			t.Fatalf("query=%q 期望 200，得到 %d", c.query, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != c.wantCT {
			t.Fatalf("query=%q Content-Type=%q 期望 %q", c.query, got, c.wantCT)
		}
		cd := rec.Header().Get("Content-Disposition")
		if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, c.wantCD) {
			t.Fatalf("query=%q Content-Disposition=%q 期望含 %q", c.query, cd, c.wantCD)
		}
		if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(body)) {
			t.Fatalf("query=%q Content-Length=%q 期望 %d", c.query, got, len(body))
		}
		if rec.Body.String() != string(body) {
			t.Fatalf("query=%q 响应体不一致", c.query)
		}
	}
}

// 非法文件名不得越权读取（保持既有 400 语义）。
func TestDownloadBackupRejectsIllegalName0663(t *testing.T) {
	s := &Server{Cfg: &config.Config{BackupDir: t.TempDir()}}
	req := httptest.NewRequest("GET", "/api/backups/../config.json/download?download=1", nil)
	req.SetPathValue("name", "../config.json")
	rec := httptest.NewRecorder()
	s.downloadBackup(rec, req)
	if rec.Code != 400 {
		t.Fatalf("非法文件名期望 400，得到 %d", rec.Code)
	}
}
