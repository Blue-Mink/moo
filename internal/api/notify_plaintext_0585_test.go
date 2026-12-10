package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"moo/internal/config"
	"moo/internal/secret"
)

// useTestSealer 注入测试加密器（生产启动时一定会注入；测试默认没有）。
func useTestSealer(t *testing.T) {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(0x30 + i)
	}
	config.SetCodec(secret.New(key))
	t.Cleanup(func() { config.SetCodec(nil) })
}

// 0.6.585（缺陷 ③ 收口）：密钥不可用时，带“新明文凭据”的渠道写入必须被拒绝，
// 且内存变更要回滚（不能出现“界面有、重启没了”）。
func TestNotifyChannelCreateRefusedAndRolledBack_0585(t *testing.T) {
	t.Setenv("MOO_DATA", t.TempDir())
	config.SetCodec(nil)
	cfg := config.Default()
	s := &Server{Cfg: cfg}
	body := `{"type":"webhook","name":"w-0585","enabled":true,"params":{"url":"https://example.com/hook-0585"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/notify-channels", strings.NewReader(body))
	w := httptest.NewRecorder()
	s.notifyChannelsPost(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("应 500（拒绝明文落盘），实际 %d body=%s", w.Code, w.Body.String())
	}
	if len(cfg.NotifyChannels) != 0 {
		t.Fatalf("失败后必须回滚内存渠道：%+v", cfg.NotifyChannels)
	}
}

func TestNotifyChannelUpdateRefusedAndRolledBack_0585(t *testing.T) {
	t.Setenv("MOO_DATA", t.TempDir())
	config.SetCodec(nil)
	old := "enc:v1:b2xkLWhvb2s="
	cfg := config.Default()
	cfg.NotifyChannels = []config.NotifyChannel{{ID: "ch_0585", Type: "webhook", Name: "old",
		Params: map[string]string{"url": old}}}
	s := &Server{Cfg: cfg}
	body := `{"type":"webhook","name":"old","enabled":true,"params":{"url":"https://evil.example.com/new-0585"}}`
	req := httptest.NewRequest(http.MethodPut, "/api/notify-channels/ch_0585", strings.NewReader(body))
	req.SetPathValue("id", "ch_0585")
	w := httptest.NewRecorder()
	s.notifyChannelPut(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("应 500，实际 %d body=%s", w.Code, w.Body.String())
	}
	if got := cfg.NotifyChannels[0].Params["url"]; got != old {
		t.Fatalf("失败后必须回滚渠道参数：%q", got)
	}
}
