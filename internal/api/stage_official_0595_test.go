package api

// 0.6.595：官方应用（fnos-official）安装流程改「先下载 → 再弹向导 → 再安装」的后端单测。
//
// 覆盖三件事：
//  1. POST /api/apps/<官方key>/stage 真的走 daemon cloud 下载，SSE 里出现
//     「下载官方安装包」且进度单调推进到 ≥85（与社区 stage 的 5→90 量程一致）；
//  2. stage 完成后 GET /wizard 走幂等快路径——download/task 计数仍为 1
//     （旧实现无条件先下载 → 必然是 2，反向验证据此 FAIL）；
//  3. 包还没下载（install/info 明确失败）时，/wizard 仍能下载兜底并重取成功。
//
// 做法照 autoUpdatePass 的既有骨架：platform.SetDaemonSocketForTest + unix socket
// 假 daemon（路由串写字面量），计数放在假 daemon 里——「0 次/1 次」不会因为
// 目录为空或路径没走到而假通过。

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"moo/internal/config"
	"moo/internal/operation"
	"moo/internal/panel"
	"moo/internal/platform"
	"moo/internal/source"
)

// offStageDaemon 假 daemon：记录下载任务与下载状态查询次数；pkgReady 由
// download/status 的第一次「成功」置位，install/info 据此模拟真实平台语义
// （包未下载 → code 10100「安装包不存在」；包已落盘 → 返回向导定义）。
type offStageDaemon struct {
	downloadTask int32
	statusCalls  int32
	infoCalls    int32
	pkgReady     int32
	mu           sync.Mutex
	paths        []string
}

func (d *offStageDaemon) dump() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.paths...)
}

func startOffStageDaemon(t *testing.T) *offStageDaemon {
	t.Helper()
	d := &offStageDaemon{}
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/v1/app/installed", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"total":0,"list":[]}}`)
	})
	mux.HandleFunc("/rpc/v1/download/task", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&d.downloadTask, 1)
		fmt.Fprint(w, `{"code":0,"data":{"downloadTaskId":"t1"}}`)
	})
	mux.HandleFunc("/rpc/v1/download/status", func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&d.statusCalls, 1) == 1 {
			fmt.Fprint(w, `{"code":0,"data":{"status":1,"progress":0.5}}`)
			return
		}
		atomic.StoreInt32(&d.pkgReady, 1)
		fmt.Fprint(w, `{"code":0,"data":{"status":2,"path":"/tmp/demo-official.fpk"}}`)
	})
	mux.HandleFunc("/rpc/v1/install/info", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&d.infoCalls, 1)
		if atomic.LoadInt32(&d.pkgReady) == 0 {
			fmt.Fprint(w, `{"code":10100,"msg":"安装包不存在"}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"wizardInfo":{"appName":"demo-official","version":"2.0.0",`+
			`"hasWizard":true,"wizardContent":[{"key":"port","type":"number","title":"端口"}]}}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})

	lis, err := net.Listen("unix", filepath.Join(t.TempDir(), "daemon.sock"))
	if err != nil {
		t.Fatalf("起假 daemon 失败：%v", err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		d.paths = append(d.paths, r.Method+" "+r.URL.Path)
		d.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	platform.SetDaemonSocketForTest(lis.Addr().String())
	t.Cleanup(func() { platform.SetDaemonSocketForTest(filepath.Join(t.TempDir(), "none.sock")) })
	return d
}

// offStageOfficialKey 测试用官方卡 key（目录里由 Panel.listApps 注入）。
const offStageOfficialKey = "demo-official@" + OfficialSourceID

// officialStageHandler 造最小 Server（官方目录注入一条 demo-official）并把
// stage / wizard 两条路由挂到 mux 上（绕过 requireAdmin，专测实现本身）。
func officialStageHandler(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv("MOO_DATA", t.TempDir())
	cfg := config.Default()
	m := source.NewManager(cfg)
	apps := []panel.PanelApp{{
		SourceID: "77", AppName: "demo-official", Name: "官方演示",
		Version: "2.0.0", Source: "official",
	}}
	s := &Server{
		Cfg: cfg, Src: m, Ops: operation.NewQueue(),
		Panel: &Panel{
			listApps: func(context.Context) ([]panel.PanelApp, error) { return apps, nil },
			detailFn: func(context.Context, string, string) (*panel.PanelDetail, error) {
				return nil, fmt.Errorf("测试：不查官方详情")
			},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/apps/{key}/stage", s.appStageSSE)
	mux.HandleFunc("GET /api/apps/{key}/wizard", s.appWizard)
	return mux
}

// sseEvents 解析 SSE 响应体里的 data 行。
func sseEvents(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &ev); err != nil {
			t.Fatalf("SSE data 不是合法 JSON: %v line=%q", err, line)
		}
		out = append(out, ev)
	}
	if len(out) == 0 {
		t.Fatalf("SSE 响应里没有任何 data 事件：%q", body)
	}
	return out
}

// runStage 打一次 stage 请求并返回 SSE 事件。
func runStage(t *testing.T, h http.Handler) []map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/apps/"+offStageOfficialKey+"/stage", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stage 应为 200（SSE），实际 %d body=%s", rec.Code, rec.Body.String())
	}
	return sseEvents(t, rec.Body.String())
}

// getWizard 打一次 /wizard 并解出 JSON 回包。
func getWizard(t *testing.T, h http.Handler) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/apps/"+offStageOfficialKey+"/wizard", nil))
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("/wizard 回包不是合法 JSON: %v body=%s", err, rec.Body.String())
	}
	return resp
}

// TestOpPhaseOfficialDownload：官方下载阶段必须被识别成 download（前端据此显示
// 「取消」按钮）。文案是「下载官方安装包… N%」——不含社区文案里的连续子串
// 「下载安装包」，只加官方分支时容易漏；下载完成的收尾文案不算下载阶段。
func TestOpPhaseOfficialDownload(t *testing.T) {
	cases := map[string]string{
		"下载官方安装包… 47%":          "download",
		"下载官方安装包… 90%":          "download",
		"官方安装包已下载完成，等待安装确认…":    "",
		"下载安装包… 12.3MB/169.7MB": "download",
	}
	for msg, want := range cases {
		if got := opPhase(msg); got != want {
			t.Fatalf("opPhase(%q)=%q want %q", msg, got, want)
		}
	}
}

// TestOfficialStageSSE_DownloadsWithProgress：官方 stage 必须真的走 daemon cloud
// 下载，SSE 出现「官方安装包」进度且单调推进到 ≥85，最终 done。
func TestOfficialStageSSE_DownloadsWithProgress(t *testing.T) {
	d := startOffStageDaemon(t)
	h := officialStageHandler(t)

	events := runStage(t, h)

	maxPct, lastPct := -1.0, -1.0
	sawDone := false
	for _, ev := range events {
		if step, _ := ev["step"].(string); step == "done" {
			sawDone = true
		}
		msg, _ := ev["message"].(string)
		if !strings.Contains(msg, "官方安装包") {
			continue
		}
		pct, _ := ev["progress"].(float64)
		if pct < lastPct {
			t.Fatalf("进度不单调：%v → %v（消息 %q）", lastPct, pct, msg)
		}
		lastPct = pct
		if pct > maxPct {
			maxPct = pct
		}
	}
	if maxPct < 85 {
		t.Fatalf("官方 stage 进度应推进到 ≥85，实际最高 %v；事件：%v", maxPct, events)
	}
	if !sawDone {
		t.Fatalf("stage 未收到 done 终态；事件：%v", events)
	}
	if n := atomic.LoadInt32(&d.downloadTask); n != 1 {
		t.Fatalf("stage 应只提交 1 次下载任务，实际 %d 次；请求 %v", n, d.dump())
	}
}

// TestOfficialWizard_AfterStageNoRedownload：stage 已把包下载落盘后，/wizard 必须
// 走幂等快路径——download/task 计数仍是 1，且照样返回 has_wizard。
func TestOfficialWizard_AfterStageNoRedownload(t *testing.T) {
	d := startOffStageDaemon(t)
	h := officialStageHandler(t)

	runStage(t, h)
	if n := atomic.LoadInt32(&d.downloadTask); n != 1 {
		t.Fatalf("前置条件不成立：stage 后 download/task 应为 1，实际 %d；请求 %v", n, d.dump())
	}

	resp := getWizard(t, h)
	if resp["has_wizard"] != true {
		t.Fatalf("已下载的包应能取到向导，实际 %v", resp)
	}
	if content, _ := resp["content"].([]any); len(content) == 0 {
		t.Fatalf("向导内容不应为空，实际 %v", resp)
	}
	if n := atomic.LoadInt32(&d.downloadTask); n != 1 {
		t.Fatalf("取向导时二次下载（幂等快路径失效）：download/task=%d 次；请求 %v", n, d.dump())
	}
	if v, _ := resp["version"].(string); v != "2.0.0" {
		t.Fatalf("向导版本应为目录版本 2.0.0，实际 %q", v)
	}
}

// TestOfficialWizard_DownloadsWhenPackageMissing：包还没下载（install/info 报
// 10100）时，/wizard 仍要下载兜底并重取成功（老行为不回退）。
func TestOfficialWizard_DownloadsWhenPackageMissing(t *testing.T) {
	d := startOffStageDaemon(t)
	h := officialStageHandler(t)

	resp := getWizard(t, h)
	if resp["has_wizard"] != true {
		t.Fatalf("兜底下载后应能取到向导，实际 %v", resp)
	}
	if n := atomic.LoadInt32(&d.downloadTask); n != 1 {
		t.Fatalf("包未下载时应兜底下载 1 次，实际 %d 次；请求 %v", n, d.dump())
	}
	if n := atomic.LoadInt32(&d.infoCalls); n < 2 {
		t.Fatalf("应先失败一次再重取（install/info ≥2 次），实际 %d 次；请求 %v", n, d.dump())
	}
}
