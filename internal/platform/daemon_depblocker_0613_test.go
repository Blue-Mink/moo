package platform

import (
	"encoding/json"
	"testing"
)

// 0.6.613：DepBlocker 兼容 appName / name / app 三种字段写法。
// 只认 appName 时，其他接口返回的依赖方会变成空名——弹窗空白、按名停用失败。
func TestDepBlockerFieldAliases_0613(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`{"appName":"a"}`, "a"},
		{`{"name":"b"}`, "b"},
		{`{"app":"c"}`, "c"},
		{`{"appName":"","name":"b2","app":"c2"}`, "b2"},
		{`{"displayName":"D"}`, ""},
	}
	for _, c := range cases {
		var d DepBlocker
		if err := json.Unmarshal([]byte(c.raw), &d); err != nil {
			t.Fatalf("%s 解析失败: %v", c.raw, err)
		}
		if d.AppName != c.want {
			t.Errorf("%s -> AppName=%q, want %q", c.raw, d.AppName, c.want)
		}
	}
	var d DepBlocker
	_ = json.Unmarshal([]byte(`{"name":"x","displayName":""}`), &d)
	if d.DisplayName != "x" {
		t.Errorf("DisplayName 应回退为 AppName，得到 %q", d.DisplayName)
	}
}
