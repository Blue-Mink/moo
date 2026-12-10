package platform

// 0.6.612：官方 cloud 升级会弹旧包的卸载向导（保留/删除数据）。无人值守没人回答，
// 平台以 10392 失败并回收任务记录（实测 trim.fileversion / leelaa.reader 连续 6 轮）。
// 本文件覆盖预检所依赖的两块纯逻辑/探测：必填字段解析 + 已装版本回读。

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUninstallWizardRequiredFieldsAny(t *testing.T) {
	// 关键点：**带 initValue 也算必填**。安装向导会拿 initValue 自动填充，
	// 卸载向导不会——平台要求用户明确选择保留/删除数据（实测两者都带 initValue，
	// 升级仍 6/6 失败）。
	content := json.RawMessage(`[
	  {"stepTitle":"卸载应用","items":[
	    {"type":"tips","helpText":"说明文字不算字段"},
	    {"type":"radio","field":"wizard_delete_data","initValue":"false",
	     "rules":[{"required":true,"message":"请选择保留或删除"}]},
	    {"type":"text","field":"note","initValue":"","rules":[{"required":false}]}
	  ]}
	]`)
	got := uninstallWizardRequiredFields(content)
	if len(got) != 1 || got[0] != "wizard_delete_data" {
		t.Fatalf("应只返回必填字段 wizard_delete_data，got %v", got)
	}
	if v := uninstallWizardRequiredFields(nil); len(v) != 0 {
		t.Fatalf("空内容应返回空，got %v", v)
	}
	// 无 required 的向导不应被拦住（否则会把能自动升级的应用误标成需人工）。
	plain := json.RawMessage(`[{"items":[{"type":"radio","field":"x","initValue":"keep"}]}]`)
	if v := uninstallWizardRequiredFields(plain); len(v) != 0 {
		t.Fatalf("无必填字段不应返回，got %v", v)
	}
}

func TestUninstallWizardRequiredUsesDaemonRoute(t *testing.T) {
	lis, err := net.Listen("unix", t.TempDir()+"/wz.sock")
	if err != nil {
		t.Fatalf("起假 daemon 失败：%v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc(routeUninstallInfo, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"wizardInfo":{"appName":"demo","hasWizard":true,`+
			`"wizardContent":[{"items":[{"type":"radio","field":"wizard_delete_data",`+
			`"initValue":"false","rules":[{"required":true}]}]}]}}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	SetDaemonSocketForTest(lis.Addr().String())

	miss, err := UninstallWizardRequired(context.Background(), "demo")
	if err != nil {
		t.Fatalf("探测失败：%v", err)
	}
	if len(miss) != 1 || miss[0] != "wizard_delete_data" {
		t.Fatalf("应探测到必填字段，got %v", miss)
	}
}

func TestUninstallWizardRequiredFailOpen(t *testing.T) {
	lis, err := net.Listen("unix", t.TempDir()+"/wz2.sock")
	if err != nil {
		t.Fatalf("起假 daemon 失败：%v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":10030,"msg":"不支持"}`)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	SetDaemonSocketForTest(lis.Addr().String())

	miss, err := UninstallWizardRequired(context.Background(), "demo")
	if err == nil || len(miss) != 0 {
		t.Fatalf("路由不支持应返回错误且清单为空（fail-open，不拦升级），got %v %v", miss, err)
	}
}

func TestInstalledVersionCaseInsensitive(t *testing.T) {
	lis, err := net.Listen("unix", t.TempDir()+"/iv.sock")
	if err != nil {
		t.Fatalf("起假 daemon 失败：%v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc(routeAppInstalled, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"total":1,"list":[{"appName":"Demo","version":"2.0.0"}]}}`)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	SetDaemonSocketForTest(lis.Addr().String())

	if v, ok := InstalledVersion(context.Background(), "demo"); !ok || v != "2.0.0" {
		t.Fatalf("大小写不敏感回读失败：got %q ok=%v", v, ok)
	}
	if _, ok := InstalledVersion(context.Background(), "missing"); ok {
		t.Fatal("不存在的应用不应返回 ok")
	}
}
