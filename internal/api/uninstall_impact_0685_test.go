package api

// 0.6.685：卸载前只读依赖预检（fail-open，不改运行态）。
import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"moo/internal/platform"
)

func startUninstallImpactDaemon(t *testing.T, installedJSON, depAppsJSON string, failCheck bool) (*int32, *atomic.Value) {
	t.Helper()
	var checks int32
	var lastApp atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/v1/app/installed", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"data":{"total":1,"list":[%s]}}`, installedJSON)
	})
	mux.HandleFunc("/rpc/v1/stop/check", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&checks, 1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if v, ok := body["appName"].(string); ok {
			lastApp.Store(v)
		}
		if failCheck {
			fmt.Fprint(w, `{"code":500,"msg":"boom"}`)
			return
		}
		fmt.Fprintf(w, `{"code":0,"data":{"dependentApps":{"isDependency":true,"dependencyApps":[%s]}}}`, depAppsJSON)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"code":0,"data":{}}`) })
	lis, err := net.Listen("unix", t.TempDir()+"/ui.sock")
	if err != nil {
		t.Fatalf("起假 daemon 失败: %v", err)
	}
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	platform.SetDaemonSocketForTest(lis.Addr().String())
	t.Cleanup(func() { platform.SetDaemonSocketForTest("/var/run/com.trim.app.center.sock") })
	return &checks, &lastApp
}

func callUninstallImpact(t *testing.T, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/apps/"+key+"/uninstall-impact", nil)
	req.SetPathValue("key", key)
	rec := httptest.NewRecorder()
	(&Server{}).appUninstallImpact(rec, req)
	return rec
}

func TestUninstallImpactListsDependentsAndRunning0685(t *testing.T) {
	calls, last := startUninstallImpactDaemon(t,
		`{"appName":"TargetApp","version":"1.0.0","status":"running"}`,
		`{"appName":"dep-a","displayName":"依赖甲","status":"running"},{"appName":"dep-b","status":"stopped"}`, false)
	rec := callUninstallImpact(t, "targetapp@src")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control=%q", rec.Header().Get("Cache-Control"))
	}
	var got uninstallImpactResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Dependents) != 2 {
		t.Fatalf("dependents=%+v", got.Dependents)
	}
	if a := got.Dependents[0]; a.AppName != "dep-a" || a.DisplayName != "依赖甲" || !a.Running {
		t.Fatalf("dep-a=%+v", a)
	}
	if b := got.Dependents[1]; b.AppName != "dep-b" || b.DisplayName != "dep-b" || b.Running {
		t.Fatalf("dep-b=%+v", b)
	}
	if atomic.LoadInt32(calls) != 1 || last.Load() != "TargetApp" {
		t.Fatalf("stop/check calls=%d appName=%v", atomic.LoadInt32(calls), last.Load())
	}
}

func TestUninstallImpactFailOpenOnDaemonError0685(t *testing.T) {
	startUninstallImpactDaemon(t,
		`{"appName":"demo","version":"1.0.0","status":"running"}`, ``, true)
	rec := callUninstallImpact(t, "demo")
	if rec.Code != http.StatusOK {
		t.Fatalf("fail-open 应 200，got %d", rec.Code)
	}
	var got uninstallImpactResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Dependents == nil || len(got.Dependents) != 0 {
		t.Fatalf("fail-open 应返回空数组而非 null：%s", rec.Body.String())
	}
}

func TestUninstallImpactSkipsUninstalled0685(t *testing.T) {
	calls, _ := startUninstallImpactDaemon(t,
		`{"appName":"other","version":"1.0.0","status":"running"}`, ``, false)
	rec := callUninstallImpact(t, "demo@src")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if atomic.LoadInt32(calls) != 0 {
		t.Fatalf("未安装不应调用 stop/check，实际 %d", atomic.LoadInt32(calls))
	}
}
