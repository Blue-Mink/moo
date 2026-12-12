package official

// 2026-12-12：设备安全访问码（fnOS「安全访问码」）契约补齐的用例。
// 契约来源：fnos-cli 0.7.0 reference/oauth.md + 二进制常量实证：
//   token/refresh 响应 JSON 字段 x_access_code（值已编码）；
//   受保护请求带 x-access-code + x-access-source: app，且不发 x-device-id；
//   响应头 x-trim-safe-code-challenge 表示被安全码策略拦截，不得当 401 刷新。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// tokenBody 生成 token 响应；accessCode 非空时带 x_access_code 字段。
func tokenBody(accessCode string) string {
	extra := ""
	if accessCode != "" {
		extra = fmt.Sprintf(`,"x_access_code":%q`, accessCode)
	}
	return `{"code":0,"data":{"access_token":"at-1","refresh_token":"rt-1",` +
		`"expires_in":3600,"scopes":["trim.appcenter.all"]` + extra + `}}`
}

// managerWithSession 走完整授权流程拿到会话（token 响应由调用方决定）。
func managerWithSession(t *testing.T, srv *httptest.Server, accessCode string) *Manager {
	t.Helper()
	m := NewManagerWithBase(t.TempDir(), srv.URL)
	if _, err := m.BeginAuthorizationAtScope("", "full"); err != nil {
		t.Fatalf("BeginAuthorizationAtScope: %v", err)
	}
	if err := m.CompleteAuthorization(context.Background(), "CODE"); err != nil {
		t.Fatalf("CompleteAuthorization: %v", err)
	}
	return m
}

// ① token 响应里的 x_access_code 落到会话，并能跨实例重载。
func TestAccessCodeStoredAndReloaded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, tokenBody("ENC%2Babc"))
	}))
	defer srv.Close()

	m := managerWithSession(t, srv, "ENC%2Babc")
	if s := m.Session(); s == nil || s.AccessCode != "ENC%2Babc" {
		t.Fatalf("会话未保存设备安全访问码: %+v", s)
	}
	if st := m.Status(time.Now()); st["access_code_saved"] != true {
		t.Errorf("状态应报告 access_code_saved=true，实际 %v", st["access_code_saved"])
	}

	// 同一数据目录的新实例应读回同一个码（plaintext 默认形态）。
	m2 := NewManagerWithBase(m.dataDir, srv.URL)
	m2.LoadSession()
	if s := m2.Session(); s == nil || s.AccessCode != "ENC%2Babc" {
		t.Fatalf("重载后设备安全访问码丢失: %+v", s)
	}
}

// ② 受保护请求带 x-access-code + x-access-source: app，且不发 x-device-id。
func TestAccessCodeHeadersOnProxy(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ogh/ac/h/") {
			got = r.Header.Clone()
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"code":0,"data":{"ok":true}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, tokenBody("CODE-123"))
	}))
	defer srv.Close()

	m := managerWithSession(t, srv, "CODE-123")
	if _, err := m.Do(context.Background(), http.MethodGet, "/app-center/v1/app/list", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if v := got.Get(accessCodeHeader); v != "CODE-123" {
		t.Errorf("x-access-code = %q，期望 CODE-123", v)
	}
	if v := got.Get(accessSourceHeader); v != accessSourceAppValue {
		t.Errorf("x-access-source = %q，期望 %q", v, accessSourceAppValue)
	}
	if v := got.Get("x-device-id"); v != "" {
		t.Errorf("按契约不得发送 x-device-id，实际 %q", v)
	}
}

// ③ 未启用安全码时不得凭空带这两个头。
func TestNoAccessCodeHeadersWhenAbsent(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ogh/ac/h/") {
			got = r.Header.Clone()
			fmt.Fprint(w, `{"code":0}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, tokenBody(""))
	}))
	defer srv.Close()

	m := managerWithSession(t, srv, "")
	if _, err := m.Do(context.Background(), http.MethodGet, "/app-center/v1/app/list", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if v := got.Get(accessCodeHeader); v != "" {
		t.Errorf("未启用安全码却发送 x-access-code=%q", v)
	}
	if v := got.Get(accessSourceHeader); v != "" {
		t.Errorf("未启用安全码却发送 x-access-source=%q", v)
	}
	if st := m.Status(time.Now()); st["access_code_saved"] != false {
		t.Errorf("未启用安全码时状态应为 false，实际 %v", st["access_code_saved"])
	}
}

// ④ 安全码挑战（403）→ 专用错误，且绝不触发 OAuth 刷新。
func TestSafeCodeChallengeDoesNotRefresh(t *testing.T) {
	var refreshes int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/ogh/ac/h/"):
			w.Header().Set(safeCodeChallengeHeader, "1")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<html>device access code required</html>")
		case r.URL.Path == "/oauthapi/refresh":
			atomic.AddInt32(&refreshes, 1)
			fmt.Fprint(w, `{"code":0,"data":{"access_token":"at-2","expires_in":3600}}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, tokenBody("CODE-123"))
		}
	}))
	defer srv.Close()

	m := managerWithSession(t, srv, "CODE-123")
	_, err := m.Do(context.Background(), http.MethodGet, "/app-center/v1/app/list", nil, nil)
	if err == nil {
		t.Fatal("安全码挑战必须报错")
	}
	if !strings.Contains(err.Error(), "设备安全访问码") {
		t.Errorf("错误文案应指向设备安全访问码，实际 %v", err)
	}
	if n := atomic.LoadInt32(&refreshes); n != 0 {
		t.Errorf("安全码挑战不得触发 OAuth 刷新，实际刷新 %d 次", n)
	}
}

// ⑤ 挑战头下 401/403/429/503 各自的语义文案（401 也不刷新）。
func TestSafeCodeChallengeStatusMessages(t *testing.T) {
	cases := []struct {
		status int
		want   string
	}{
		{http.StatusUnauthorized, "缺失或无效"},
		{http.StatusForbidden, "被拒绝或暂时封禁"},
		{http.StatusTooManyRequests, "验证受限"},
		{http.StatusServiceUnavailable, "验证服务不可用"},
	}
	for _, c := range cases {
		var refreshes int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/ogh/ac/h/"):
				w.Header().Set(safeCodeChallengeHeader, "1")
				w.WriteHeader(c.status)
				fmt.Fprint(w, "challenge")
			case r.URL.Path == "/oauthapi/refresh":
				atomic.AddInt32(&refreshes, 1)
				fmt.Fprint(w, `{"code":0,"data":{"access_token":"at-2","expires_in":3600}}`)
			default:
				fmt.Fprint(w, tokenBody("CODE"))
			}
		}))
		m := managerWithSession(t, srv, "CODE")
		_, err := m.Do(context.Background(), http.MethodGet, "/app-center/v1/app/list", nil, nil)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("HTTP %d: 期望错误含 %q，实际 %v", c.status, c.want, err)
		}
		if n := atomic.LoadInt32(&refreshes); n != 0 {
			t.Errorf("HTTP %d: 挑战不得刷新，实际 %d 次", c.status, n)
		}
	}
}

// ⑥ 刷新请求带安全码头；响应未带回新码时保留旧码。
func TestRefreshCarriesAndPreservesAccessCode(t *testing.T) {
	var gotCode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oauthapi/refresh":
			gotCode = r.Header.Get(accessCodeHeader)
			fmt.Fprint(w, `{"code":0,"data":{"access_token":"at-2","expires_in":3600}}`)
		default:
			fmt.Fprint(w, tokenBody("CODE-KEEP"))
		}
	}))
	defer srv.Close()

	m := managerWithSession(t, srv, "CODE-KEEP")
	m.mu.Lock()
	m.session.ExpiresAt = time.Now().Add(-time.Minute).UnixMilli()
	m.mu.Unlock()
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if gotCode != "CODE-KEEP" {
		t.Errorf("刷新未携带 x-access-code，实际 %q", gotCode)
	}
	s := m.Session()
	if s == nil || s.AccessToken != "at-2" || s.AccessCode != "CODE-KEEP" {
		t.Fatalf("刷新后会话不正确（应换 token、保留安全码）: %+v", s)
	}
}

// ⑦ 非法安全码（控制字符）在授权阶段就拒绝，不写会话。
func TestInvalidAccessCodeRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":0,"data":{"access_token":"at-1","expires_in":3600,"x_access_code":"BAD\u0001CODE"}}`)
	}))
	defer srv.Close()

	m := NewManagerWithBase(t.TempDir(), srv.URL)
	if _, err := m.BeginAuthorizationAtScope("", "full"); err != nil {
		t.Fatalf("BeginAuthorizationAtScope: %v", err)
	}
	err := m.CompleteAuthorization(context.Background(), "CODE")
	if err == nil || !strings.Contains(err.Error(), "控制字符") {
		t.Fatalf("非法安全码必须拒绝，实际 %v", err)
	}
	if m.Session() != nil {
		t.Error("失败不得写入会话")
	}
}

// ⑧ 无挑战头时 429/503 也给出可操作文案。
func TestPlainStatusMessages(t *testing.T) {
	cases := []struct {
		status int
		want   string
	}{{http.StatusTooManyRequests, "请求过于频繁"}, {http.StatusServiceUnavailable, "面板服务暂不可用"}}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/ogh/ac/h/") {
				w.WriteHeader(c.status)
				fmt.Fprint(w, "busy")
				return
			}
			fmt.Fprint(w, tokenBody("CODE"))
		}))
		m := managerWithSession(t, srv, "CODE")
		_, err := m.Do(context.Background(), http.MethodGet, "/app-center/v1/app/list", nil, nil)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("HTTP %d: 期望 %q，实际 %v", c.status, c.want, err)
		}
	}
}
