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

func TestFsMkdirRouteMethodsAndAuth0681Blind(t *testing.T) {
	root := withMkdirFixture0681(t)
	s := &Server{Cfg: &config.Config{}}
	h := s.Handler(true)
	do := func(method, body string, admin, csrf bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/app/moo/api/fs/mkdir", strings.NewReader(body))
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
	good := `{"parent":"/vol1/media","name":"route-blind"}`

	// 错误方法：GET / PUT / DELETE / PATCH → 405
	for _, m := range []string{"GET", "PUT", "DELETE", "PATCH"} {
		rec := do(m, "", true, true)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s 期望 405 得到 %d: %s", m, rec.Code, rec.Body.String())
		}
	}
	// 非管理员（即使带 CSRF 头）→ 403
	rec := do("POST", good, false, true)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非管理员期望 403 得到 %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "vol1", "media", "route-blind")); err == nil {
		t.Fatal("非管理员请求不得创建目录")
	}
	// 管理员缺 CSRF → 400
	rec = do("POST", good, true, false)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺 X-Moo-Admin 期望 400 得到 %d: %s", rec.Code, rec.Body.String())
	}
	// 非法 JSON → 400
	for _, body := range []string{`{bad`, `[]`, `null`, `{"parent":123}`} {
		rec = do("POST", body, true, true)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("非法 JSON %q 期望 400 得到 %d: %s", body, rec.Code, rec.Body.String())
		}
	}
	// 超大请求体（>64KB）→ 400
	big := `{"parent":"/vol1/media","name":"` + strings.Repeat("a", 70<<10) + `"}`
	rec = do("POST", big, true, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("超大 body 期望 400 得到 %d: %s", rec.Code, rec.Body.String())
	}
	// 缺 parent / 非法 name → 400
	for _, body := range []string{`{"name":"x"}`, `{"parent":"/vol1/media","name":".hidden"}`} {
		rec = do("POST", body, true, true)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body=%s 期望 400 得到 %d: %s", body, rec.Code, rec.Body.String())
		}
	}
	// 管理员合法 POST → 200 且目录落盘
	rec = do("POST", good, true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法 POST 期望 200 得到 %d: %s", rec.Code, rec.Body.String())
	}
	if info, err := os.Stat(filepath.Join(root, "vol1", "media", "route-blind")); err != nil || !info.IsDir() {
		t.Fatalf("路由创建目录失败: %v", err)
	}
}
