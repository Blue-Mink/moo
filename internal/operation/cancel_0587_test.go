package operation

import (
	"context"
	"testing"
	"time"
)

// 0.6.587（用户实报「下载卡住且没有取消」）：取消必须真停——运行中取消 ctx、
// 排队中直接撤出；终态记 canceled 而不是 error。

func waitState0587(t *testing.T, q *Queue, id, want string) View {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if v := q.Status(id); v != nil && v.State == want {
			return *v
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v := q.Status(id); v != nil {
		t.Fatalf("终态=%s 期望 %s", v.State, want)
	}
	t.Fatalf("找不到操作 %s", id)
	return View{}
}

func TestCancelRunning_0587(t *testing.T) {
	q := NewQueue()
	started := make(chan struct{})
	v, err := q.Start("install", "demo", func(ctx context.Context, _ func(string, float64)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := q.Cancel(v.ID); err != nil {
		t.Fatalf("取消失败: %v", err)
	}
	got := waitState0587(t, q, v.ID, StateCanceled)
	if got.State != StateCanceled || got.FinishedAt.IsZero() {
		t.Fatalf("终态不对: %+v", got)
	}
}

func TestCancelQueued_0587(t *testing.T) {
	q := NewQueue()
	started := make(chan struct{})
	release := make(chan struct{})
	v1, _ := q.Start("install", "first", func(ctx context.Context, _ func(string, float64)) error {
		close(started)
		<-release
		return nil
	})
	<-started
	ran := false
	v2, _ := q.Start("install", "second", func(ctx context.Context, _ func(string, float64)) error {
		ran = true
		return nil
	})
	if _, err := q.Cancel(v2.ID); err != nil {
		t.Fatalf("排队取消失败: %v", err)
	}
	waitState0587(t, q, v2.ID, StateCanceled)
	close(release)
	waitState0587(t, q, v1.ID, StateDone)
	if ran {
		t.Fatal("已取消的排队操作仍被执行")
	}
}

func TestCancelUnknown_0587(t *testing.T) {
	q := NewQueue()
	if _, err := q.Cancel("nope"); err == nil {
		t.Fatal("未知 id 应报错")
	}
}
