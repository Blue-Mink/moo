package api

// 0.6.612（用户实报）：有声书 / 文件版本管理两个官方应用的自动更新每 6 小时
// 失败一轮，队列恒定显示「需人工处理」。根因：官方 cloud 升级会先弹旧包的
// **卸载向导**（保留/删除应用数据），无人值守没人回答，平台以 10392 失败并
// 回收任务记录。本文件覆盖：预检命中 → 不下载、不建任务、记 12h 负缓存。
//
// 关键做法沿用 autoupdate_pass_merged_test.go：假 daemon + 真 autoUpdatePass 跑一轮，
// 用 download/task 计数断言「确实没进升级通道」——否则「0 次」可能是空转。

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"moo/internal/platform"
)

func startWizardDaemon(t *testing.T, hasWizard bool) *int32 {
	t.Helper()
	var upgrades int32
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/v1/app/installed", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"total":1,"list":[{"appName":"demo",`+
			`"name":"演示","version":"1.0.0","sourceID":"src-1","status":"running",`+
			`"upgradeInfo":{"version":"2.0.0","autoUpdateFailed":false}}]}}`)
	})
	mux.HandleFunc("/rpc/v1/uninstall/info", func(w http.ResponseWriter, r *http.Request) {
		if !hasWizard {
			fmt.Fprint(w, `{"code":0,"data":{"wizardInfo":{"appName":"demo","hasWizard":false}}}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"wizardInfo":{"appName":"demo","hasWizard":true,`+
			`"wizardContent":[{"stepTitle":"卸载应用","items":[{"type":"radio",`+
			`"field":"wizard_delete_data","initValue":"false","rules":[{"required":true}]}]}]}}}`)
	})
	mux.HandleFunc("/rpc/v1/download/task", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&upgrades, 1)
		fmt.Fprint(w, `{"code":16000,"msg":"测试注入：下载拒绝"}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})
	lis, err := net.Listen("unix", t.TempDir()+"/wz-api.sock")
	if err != nil {
		t.Fatalf("起假 daemon 失败：%v", err)
	}
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	// 不恢复全局 socket：同包其它用例（autoupdate_pass_* 等）各自会重新设置。
	platform.SetDaemonSocketForTest(lis.Addr().String())
	return &upgrades
}

// TestAutoUpdateSkipsOfficialUninstallWizard 预检命中 → 不进升级通道，写 12h 负缓存。
func TestAutoUpdateSkipsOfficialUninstallWizard(t *testing.T) {
	up := startWizardDaemon(t, true)
	s := autoUpdateTestServer(t, true)
	requirePending(t, s)

	runAutoUpdatePass(t, s)
	if n := atomic.LoadInt32(up); n != 0 {
		t.Fatalf("卸载向导必填时必须跳过、不建任务，实际进入升级通道 %d 次", n)
	}
	skips := s.autoUpdateSkips()
	var hit *autoUpdateSkipEntry
	for _, e := range skips {
		if e.App == "demo" && e.Reason == autoUpdateSkipReasonUninstallWizard {
			ee := e
			hit = &ee
		}
	}
	if hit == nil {
		t.Fatalf("应写入 uninstall-wizard 负缓存，实际条目 %+v", skips)
	}
	if hit.Missing != "wizard_delete_data" {
		t.Fatalf("缺项清单应记录向导字段，got %q", hit.Missing)
	}
	until, err := time.Parse(time.RFC3339, hit.Until)
	if err != nil {
		t.Fatalf("Until 解析失败：%v", err)
	}
	if d := time.Until(until); d < 11*time.Hour || d > 13*time.Hour {
		t.Fatalf("静默时长应为 12h，实际 %v", d)
	}
}

// TestAutoUpdateAttemptsWhenNoUninstallWizard 正控：同一夹具关掉卸载向导，
// 必须真的进升级通道——否则上面的「0 次」可能只是空转。
func TestAutoUpdateAttemptsWhenNoUninstallWizard(t *testing.T) {
	up := startWizardDaemon(t, false)
	s := autoUpdateTestServer(t, true)
	requirePending(t, s)

	runAutoUpdatePass(t, s)
	if n := atomic.LoadInt32(up); n == 0 {
		t.Fatal("无卸载向导时应尝试升级，实际一次都没进升级通道")
	}
}

// TestManualReasonLabelUninstallWizard 「需人工处理」横幅的可读原因。
func TestManualReasonLabelUninstallWizard(t *testing.T) {
	if got := manualReasonLabel(autoUpdateSkipReasonUninstallWizard); got != "需在应用中心确认卸载向导后升级" {
		t.Fatalf("原因文案不符：%q", got)
	}
}
