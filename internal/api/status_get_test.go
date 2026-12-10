package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// /api/status 必须同时给出 ok + service：外部（Moo Mate / 看门狗）靠它区分
// 「端口通但换了别的服务」与「Moo 真的在跑」（0.6.613）。
func TestStatusGet_ExposesOkAndService(t *testing.T) {
	s := &Server{Version: "0.6.613"}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/status", nil)
	s.statusGet(rec, req)

	if ct := rec.Header().Get("Content-Type"); ct == "" {
		t.Errorf("缺少 Content-Type")
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON: %v (%s)", err, rec.Body.String())
	}
	if body["ok"] != true {
		t.Errorf("ok 应为 true，实际 %v", body["ok"])
	}
	if body["service"] != "moo" {
		t.Errorf("service 应为 moo，实际 %v", body["service"])
	}
	if body["version"] != "0.6.613" {
		t.Errorf("version 应透传，实际 %v", body["version"])
	}
	if body["platform"] != "fnos" {
		t.Errorf("platform 应为 fnos，实际 %v", body["platform"])
	}
}
