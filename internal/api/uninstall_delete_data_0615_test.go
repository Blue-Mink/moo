package api

// 0.6.615：卸载「保留数据 / 删除数据」二选一 —— 查询参数解析的契约测试。
// 反向验证：把 uninstallDeleteData 改回「恒 false」或去掉校验，本用例必 FAIL。

import (
	"net/http/httptest"
	"testing"
)

func TestUninstallDeleteData0615(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
		bad  bool
	}{
		{"", false, false},      // 缺省 = 保留数据
		{"0", false, false},     // 显式保留
		{"false", false, false}, // 显式保留
		{"1", true, false},      // 删除数据
		{"true", true, false},   // 删除数据
		{"TRUE", true, false},   // 大小写不敏感（ParseBool）
		{" 1 ", true, false},    // 前后空白容忍
		{"2", false, true},      // 非法 → 400，不猜
		{"yes", false, true},    // 非法 → 400
		{"delete", false, true}, // 非法 → 400
	}
	for _, c := range cases {
		req := httptest.NewRequest("POST", "/api/apps/demo/uninstall", nil)
		if c.raw != "" {
			// 用 Query().Set 走一次编码：raw 里可能带空格（" 1 "），直接拼 URL 会 panic。
			q := req.URL.Query()
			q.Set("delete_data", c.raw)
			req.URL.RawQuery = q.Encode()
		}
		got, err := uninstallDeleteData(req)
		if c.bad {
			if err == nil {
				t.Fatalf("delete_data=%q 应返回错误，实际 got=%v", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("delete_data=%q 不应报错: %v", c.raw, err)
		}
		if got != c.want {
			t.Fatalf("delete_data=%q 期望 %v，实际 %v", c.raw, c.want, got)
		}
	}
}
