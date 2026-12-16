package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"moo/internal/config"
)

func TestFsMkdirRouteAuthMethod0681(t *testing.T) {
	root := withMkdirFixture0681(t)
	s := &Server{Cfg: &config.Config{}}
	h := s.Handler(true)
	do := func(method, path, body string, admin, csrf bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if admin {
			req.Header.Set("X-Trim-Isadmin", "true")
		}
		if csrf {
			req.Header.Set("X-Moo-Admin", "1")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	goodBody := `{"parent":"/vol1/media","name":"via-route"}`

	// 非管理员 → 403
	rec := do("POST", "/app/moo/api/fs/mkdir", goodBody, false, true)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非管理员期望 403 得到 %d: %s", rec.Code, rec.Body.String())
	}
	// 管理员但缺 CSRF 头 → 400
	rec = do("POST", "/app/moo/api/fs/mkdir", goodBody, true, false)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺 X-Moo-Admin 期望 400 得到 %d: %s", rec.Code, rec.Body.String())
	}
	// 错误方法 GET → 405（仅注册 POST）
	rec = do("GET", "/app/moo/api/fs/mkdir?parent=/vol1/media&name=x", "", true, true)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 期望 405 得到 %d: %s", rec.Code, rec.Body.String())
	}
	// 管理员 POST → 200 且目录落盘
	rec = do("POST", "/app/moo/api/fs/mkdir", goodBody, true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("管理员 POST 期望 200 得到 %d: %s", rec.Code, rec.Body.String())
	}
	if info, err := os.Stat(filepath.Join(root, "vol1", "media", "via-route")); err != nil || !info.IsDir() {
		t.Fatalf("经由路由创建目录失败: %v", err)
	}
	// 非法 JSON → 400
	rec = do("POST", "/app/moo/api/fs/mkdir", `{bad`, true, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 JSON 期望 400 得到 %d: %s", rec.Code, rec.Body.String())
	}
}
