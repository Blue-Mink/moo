package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func doShareQR(t *testing.T, s *Server, text string, size string) *httptest.ResponseRecorder {
	t.Helper()
	q := url.Values{}
	if text != "" {
		q.Set("text", text)
	}
	if size != "" {
		q.Set("size", size)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/share/qr?"+q.Encode(), nil)
	rec := httptest.NewRecorder()
	s.shareQRGet(rec, req)
	return rec
}

func TestShareQRGet_OK_0618(t *testing.T) {
	s := &Server{}
	rec := doShareQR(t, s, "https://github.com/wushuo894/ani-rss", "256")
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content-type=%q", ct)
	}
	b := rec.Body.Bytes()
	if len(b) < 100 || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Fatalf("not a png: len=%d", len(b))
	}
}

// 同一 text+size 第二次必须命中缓存（字节完全一致，且不再走编码路径）。
func TestShareQRGet_Cache_0618(t *testing.T) {
	s := &Server{}
	a := doShareQR(t, s, "飞牛NAS 应用中心 · 搜索「100B Cards」", "256")
	b := doShareQR(t, s, "飞牛NAS 应用中心 · 搜索「100B Cards」", "256")
	if a.Code != 200 || b.Code != 200 {
		t.Fatalf("codes=%d,%d", a.Code, b.Code)
	}
	if !bytes.Equal(a.Body.Bytes(), b.Body.Bytes()) {
		t.Fatal("cached response differs")
	}
	if len(s.shareQR.data) != 1 {
		t.Fatalf("cache entries=%d", len(s.shareQR.data))
	}
}

func TestShareQRGet_BadInput_0618(t *testing.T) {
	s := &Server{}
	if rec := doShareQR(t, s, "", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty text code=%d", rec.Code)
	}
	long := make([]byte, shareQRMaxText+1)
	for i := range long {
		long[i] = 'a'
	}
	if rec := doShareQR(t, s, string(long), ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("long text code=%d", rec.Code)
	}
	for _, sz := range []string{"0", "100", "2048", "abc"} {
		if rec := doShareQR(t, s, "https://example.com", sz); rec.Code != http.StatusBadRequest {
			t.Fatalf("size=%s code=%d", sz, rec.Code)
		}
	}
}
