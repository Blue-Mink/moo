package netguard

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCheckRedirectBlocksPrivate0686(t *testing.T) {
	SetTrustedOrigins(func() []Origin {
		return []Origin{{Scheme: "http", Host: "127.0.0.1", Port: "38108"}}
	})
	defer SetTrustedOrigins(nil)

	publicVia := []*http.Request{httptest.NewRequest("GET", "https://93.184.216.34/start", nil)}
	// 重定向到可信 origin 的私有地址也不得继承许可
	toTrusted := httptest.NewRequest("GET", "http://127.0.0.1:38108/secret", nil)
	if err := CheckRedirect(toTrusted, publicVia); err == nil {
		t.Fatal("重定向到可信私有 origin 必须拒绝（不继承豁免）")
	}
	toPrivate := httptest.NewRequest("GET", "http://127.0.0.1:38109/secret", nil)
	if err := CheckRedirect(toPrivate, publicVia); err == nil {
		t.Fatal("重定向到私网必须拒绝")
	}
	toPublic := httptest.NewRequest("GET", "https://93.184.216.34/next", nil)
	if err := CheckRedirect(toPublic, publicVia); err != nil {
		t.Fatalf("重定向到公共地址应放行: %v", err)
	}
	many := make([]*http.Request, 10)
	if err := CheckRedirect(toPublic, many); err == nil {
		t.Fatal("超过 10 跳应拒绝")
	}
}

func TestClientRedirectFlowBlocksPrivate0686(t *testing.T) {
	calls := 0
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://127.0.0.1:38108/leak"}},
				Body:       io.NopCloser(http.NoBody),
				Request:    r,
			}, nil
		}
		return nil, errors.New("不应跟随私有重定向")
	})
	c := &http.Client{Transport: rt, CheckRedirect: CheckRedirect}
	_, err := c.Get("https://93.184.216.34/start")
	if err == nil {
		t.Fatal("私有重定向应返回错误")
	}
	if calls != 1 {
		t.Fatalf("不应发起重定向请求: calls=%d", calls)
	}
}
