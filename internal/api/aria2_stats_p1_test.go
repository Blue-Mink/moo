package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"moo/internal/task"
)

func TestAria2StatsEndpointP1(t *testing.T) {
	// 未初始化引擎：返回 available=false + error 说明
	s := &Server{Cfg: nil}
	rec := httptest.NewRecorder()
	s.aria2StatsGet(rec, httptest.NewRequest(http.MethodGet, "/api/aria2/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("未初始化引擎应 200，实际 %d", rec.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if resp["aria2_available"] != false {
		t.Errorf("aria2_available 应为 false: %v", resp)
	}
	if _, ok := resp["error"]; !ok {
		t.Errorf("未初始化时应带 error 字段: %v", resp)
	}
	// 已初始化引擎：字段齐全、初始计数为 0、egress 未启动
	eng := task.NewEngine("/tmp/fake-aria2")
	s2 := &Server{Tasks: &task.Manager{Engine: eng}}
	rec2 := httptest.NewRecorder()
	s2.aria2StatsGet(rec2, httptest.NewRequest(http.MethodGet, "/api/aria2/stats", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("统计应 200，实际 %d", rec2.Code)
	}
	var r2 map[string]any
	if err := json.Unmarshal(rec2.Body.Bytes(), &r2); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if r2["aria2_available"] != true {
		t.Errorf("aria2_available 应为 true: %v", r2)
	}
	for _, k := range []string{"aria2_conn", "min_aria2_bytes", "attempts", "success", "failed", "fallbacks", "last_fallback", "egress_protected"} {
		if _, ok := r2[k]; !ok {
			t.Errorf("响应缺字段 %q: %v", k, r2)
		}
	}
	if r2["egress_protected"] != false {
		t.Errorf("未使用前 egress_protected 应为 false: %v", r2)
	}
	if r2["fallbacks"].(float64) != 0 || r2["attempts"].(float64) != 0 {
		t.Errorf("初始计数应为 0: %v", r2)
	}
}
