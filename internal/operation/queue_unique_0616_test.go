package operation

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// 0.6.616：同 target 的并发提交只能有一个成功，其余返回 ErrOpBusy。
func TestStartUnique_ConcurrentSameTargetOnlyOne(t *testing.T) {
	q := NewQueue()
	gate := make(chan struct{})
	var wg sync.WaitGroup
	okCh := make(chan View, 8)
	busyCh := make(chan View, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := q.StartUnique("install", "app-x", func(ctx context.Context, progress func(string, float64)) error {
				<-gate
				return nil
			})
			if err == nil {
				okCh <- v
			} else if errors.Is(err, ErrOpBusy) {
				busyCh <- v
			} else {
				t.Errorf("意外错误: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(okCh) != 1 || len(busyCh) != 7 {
		t.Fatalf("应 1 成功 7 busy，实际 ok=%d busy=%d", len(okCh), len(busyCh))
	}
	winner := <-okCh
	for i := 0; i < 7; i++ {
		if v := <-busyCh; v.ID != winner.ID {
			t.Fatalf("busy 应返回现有操作 ID %s，实际 %s", winner.ID, v.ID)
		}
	}
	close(gate)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(q.History()) < 1 {
		time.Sleep(10 * time.Millisecond)
	}
}

// 不同 target 互不阻塞（保留并行/排队设计）。
func TestStartUnique_DifferentTargetsNotBlocked(t *testing.T) {
	q := NewQueue()
	gate := make(chan struct{})
	if _, err := q.StartUnique("install", "app-a", func(ctx context.Context, progress func(string, float64)) error {
		<-gate
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	v2, err := q.StartUnique("install", "app-b", func(ctx context.Context, progress func(string, float64)) error { return nil })
	if err != nil {
		t.Fatalf("不同 target 不应 busy: %v", err)
	}
	if v2.State != StateQueued {
		t.Fatalf("limit=1 时第二个应排队，实际 %q", v2.State)
	}
	close(gate)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(q.History()) < 2 {
		time.Sleep(10 * time.Millisecond)
	}
}

// 上一个同 target 操作结束后可再次提交（重装/重试用例不被永久卡死）。
func TestStartUnique_AllowsAgainAfterFinish(t *testing.T) {
	q := NewQueue()
	done := make(chan struct{})
	if _, err := q.StartUnique("install", "app-y", func(ctx context.Context, progress func(string, float64)) error {
		close(done)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	<-done
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(q.History()) < 1 {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := q.StartUnique("install", "app-y", func(ctx context.Context, progress func(string, float64)) error { return nil }); err != nil {
		t.Fatalf("结束后再次提交应成功: %v", err)
	}
}

// 短操作（start）不受同 target 的长操作阻塞。
func TestStartUnique_ShortKindNotBlocked(t *testing.T) {
	q := NewQueue()
	gate := make(chan struct{})
	if _, err := q.StartUnique("install", "app-z", func(ctx context.Context, progress func(string, float64)) error {
		<-gate
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.StartUnique("start", "app-z", func(ctx context.Context, progress func(string, float64)) error { return nil }); err != nil {
		t.Fatalf("start 不应被 install 阻塞: %v", err)
	}
	close(gate)
}
