package pipeline

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"moo/internal/platform"
)

// 0.6.617（FnDepot#27）：下载目录不可写时必须回退到兜底目录并给出可读进度，
// 两处都不可写才报错，且文案要指路（设置页换目录）。

func TestDirWritable_0617(t *testing.T) {
	root := t.TempDir()
	if err := dirWritable(filepath.Join(root, "sub")); err != nil {
		t.Fatalf("正常目录被判不可写: %v", err)
	}
	f := filepath.Join(root, "plainfile")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := dirWritable(f); err == nil {
		t.Fatal("文件路径被误判为可写目录")
	}
}

func TestResolveDownloadDirFallback_0617(t *testing.T) {
	root := t.TempDir()
	bad := filepath.Join(root, "not-a-dir")
	if err := os.WriteFile(bad, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fallback := filepath.Join(root, "downloads")
	p := &Pipeline{Downloads: bad, FallbackDownloads: fallback}

	var msgs []string
	dir, err := p.resolveDownloadDir(func(msg string, pct float64) { msgs = append(msgs, msg) })
	if err != nil {
		t.Fatalf("有可用兜底目录时不应报错: %v", err)
	}
	if dir != fallback {
		t.Fatalf("未回退到兜底目录: got %q want %q", dir, fallback)
	}
	if len(msgs) == 0 || !strings.Contains(msgs[0], "已临时改用") {
		t.Fatalf("进度里没有告知已回退: %v", msgs)
	}

	bad2 := filepath.Join(root, "also-bad")
	if err := os.WriteFile(bad2, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	p2 := &Pipeline{Downloads: bad, FallbackDownloads: bad2}
	_, err = p2.resolveDownloadDir(nil)
	if err == nil {
		t.Fatal("两处都不可写竟然不报错")
	}
	if !strings.Contains(err.Error(), "请在设置页更换 FPK 下载目录") {
		t.Fatalf("报错未给出处置建议: %v", err)
	}
}

func TestResolveDownloadDirPrimaryOK_0617(t *testing.T) {
	root := t.TempDir()
	good := filepath.Join(root, "dl")
	p := &Pipeline{Downloads: good, FallbackDownloads: filepath.Join(root, "fb")}
	dir, err := p.resolveDownloadDir(nil)
	if err != nil || dir != good {
		t.Fatalf("主目录可用时应直接用主目录: dir=%q err=%v", dir, err)
	}
}

func TestOutcomeVerifyBudget_0617(t *testing.T) {
	unknown := fmt.Errorf("升级失败：%w", platform.ErrTaskOutcomeUnknown)
	if got := outcomeVerifyBudget(unknown); got != 90*time.Second {
		t.Fatalf("结果未知的复核预算 = %v（期望 90s）：大应用后台仍在执行，20s 必然误报失败", got)
	}
	if got := outcomeVerifyBudget(errors.New("端口冲突 10500")); got != 20*time.Second {
		t.Fatalf("普通错误的复核预算被改动: %v", got)
	}
	if got := outcomeVerifyBudget(nil); got != 20*time.Second {
		t.Fatalf("err=nil 的预算: %v", got)
	}
}
