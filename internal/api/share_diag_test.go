package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 0.6.625：手机 WebView 行为上报端点——合法 JSON 写一行日志并回 204，
// 坏请求 400，且绝不能因为上报内容而 panic（不可信输入）。
func TestShareDiag(t *testing.T) {
	s := &Server{}
	ok := `{"a":"copy","p":"exec","ok":true,"e":"","f":{"mobile":true,"clip":false}}`
	w := httptest.NewRecorder()
	s.shareDiag(w, httptest.NewRequest(http.MethodPost, "/api/share/diag", strings.NewReader(ok)))
	if w.Code != http.StatusNoContent {
		t.Fatalf("合法上报应 204，实得 %d", w.Code)
	}

	// 0.6.633：原生桥探针（a=probe）长键名清单也要 204，不被截断成坏请求
	probe := `{"a":"probe","p":"` + strings.Repeat("FNOSBridge:object,", 30) + `","ok":true,"f":{"fnos":true}}`
	w3 := httptest.NewRecorder()
	s.shareDiag(w3, httptest.NewRequest(http.MethodPost, "/api/share/diag", strings.NewReader(probe)))
	if w3.Code != http.StatusNoContent {
		t.Fatalf("探针上报应 204，实得 %d", w3.Code)
	}

	for _, bad := range []string{"not-json", `{"a":1}`, strings.Repeat("x", 4096)} {
		w2 := httptest.NewRecorder()
		s.shareDiag(w2, httptest.NewRequest(http.MethodPost, "/api/share/diag", strings.NewReader(bad)))
		if w2.Code != http.StatusBadRequest {
			t.Fatalf("坏上报 %q 应 400，实得 %d", bad[:min(len(bad), 12)], w2.Code)
		}
	}
}
