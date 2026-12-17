package api

// 0.6.685：依赖阶段进度消息带依赖方名字（供前端 toast 使用）。
import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestWithUpgradeDepsProgressNames0685(t *testing.T) {
	startDepDaemon(t, "")
	s := depTestServer(t)
	var msgs []string
	called := false
	err := s.withUpgradeDeps(context.Background(), "target-app", true,
		func(msg string, pct float64) { msgs = append(msgs, fmt.Sprintf("%s|%.0f", msg, pct)) },
		func() error { called = true; return nil })
	if err != nil || !called {
		t.Fatalf("withUpgradeDeps err=%v called=%v", err, called)
	}
	joined := strings.Join(msgs, "\n")
	wants := []string{
		"正在停用依赖应用：dep-a、dep-b…",
		"已停用依赖应用：dep-a、dep-b，开始升级…",
		"正在恢复依赖应用：dep-a、dep-b…",
		"已恢复依赖应用：dep-a、dep-b",
	}
	last := -1
	for _, w := range wants {
		i := strings.Index(joined, w)
		if i < 0 {
			t.Fatalf("缺少进度消息 %q；实际：%s", w, joined)
		}
		if i < last {
			t.Fatalf("进度消息顺序异常：%s", joined)
		}
		last = i
	}
}
