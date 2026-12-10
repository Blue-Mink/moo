//go:build linux

package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeSigDaemon 模拟 install/info + install/task：
// infoBody 控制 install/info 的返回；failInfo=true 时该接口报错。
type fakeSigDaemon struct {
	mux        *http.ServeMux
	instBody   map[string]any
	instCalls  int32
	infoCalled int32
}

func newFakeSigDaemon(t *testing.T, infoJSON string, failInfo bool) *fakeSigDaemon {
	t.Helper()
	d := &fakeSigDaemon{mux: http.NewServeMux()}
	d.mux.HandleFunc("/rpc/v1/install/info", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&d.infoCalled, 1)
		if failInfo {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"code":500,"msg":"boom"}`)
			return
		}
		fmt.Fprint(w, infoJSON)
	})
	d.mux.HandleFunc("/rpc/v1/install/task", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&d.instCalls, 1)
		_ = json.NewDecoder(r.Body).Decode(&d.instBody)
		fmt.Fprint(w, `{"code":0,"msg":"","data":{"taskId":"t-sig"}}`)
	})
	d.mux.HandleFunc("/rpc/v1/common/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"msg":"","data":{"status":2,"progress":100}}`)
	})
	lis, err := net.Listen("unix", shortSock(t))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(d.mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	orig := daemonSocket
	daemonSocket = lis.Addr().String()
	t.Cleanup(func() { daemonSocket = orig })
	return d
}

const sigInfoUnsigned = `{"code":0,"msg":"","data":{"packageVerification":{"status":"unsigned","reason":"signature missing","fingerprint":"fp-abc","requiresConfirmation":true}}}`

// 未签名包：必须回传 platform 给的 fingerprint，否则 10900 拒绝安装。
func TestInstallFpk_UnsignedPackage_SendsSignatureConfirmation(t *testing.T) {
	d := newFakeSigDaemon(t, sigInfoUnsigned, false)
	if err := InstallFpk(context.Background(), fpkStaged(), 1, true, nil, nil); err != nil {
		t.Fatalf("未签名包应带确认继续安装: %v", err)
	}
	sp := instSystemParams(t, d.instBody)
	if sp["signatureConfirmation"] != "fp-abc" {
		t.Errorf("应回传 fingerprint=fp-abc，实际: %v", sp)
	}
	if sp["immediateStart"] != true {
		t.Errorf("startAfter=true 应透传 immediateStart=true，实际: %v", sp["immediateStart"])
	}
}

// 设置「安装后不启动」：immediateStart 必须为 false。
func TestInstallFpk_NoAutoStart(t *testing.T) {
	d := newFakeSigDaemon(t, sigInfoUnsigned, false)
	if err := InstallFpk(context.Background(), fpkStaged(), 1, false, nil, nil); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	sp := instSystemParams(t, d.instBody)
	if sp["immediateStart"] != false {
		t.Errorf("startAfter=false 应透传 immediateStart=false，实际: %v", sp["immediateStart"])
	}
}

// 要求确认却没指纹：必须 fail-closed（不提交任务），并给出可执行文案。
func TestInstallFpk_RequiresConfirmationWithoutFingerprint_FailsClosed(t *testing.T) {
	d := newFakeSigDaemon(t, `{"code":0,"msg":"","data":{"packageVerification":{"status":"unsigned","requiresConfirmation":true}}}`, false)
	err := InstallFpk(context.Background(), fpkStaged(), 1, true, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "未返回可确认的包指纹") {
		t.Fatalf("应 fail-closed 并提示无指纹，实际: %v", err)
	}
	if atomic.LoadInt32(&d.instCalls) != 0 {
		t.Error("fail-closed 时不得提交安装任务")
	}
}

// install/info 不可用：保持旧行为（不阻断、不带 confirmation）。
func TestInstallFpk_InfoError_DoesNotBlock(t *testing.T) {
	d := newFakeSigDaemon(t, "", true)
	if err := InstallFpk(context.Background(), fpkStaged(), 1, true, nil, nil); err != nil {
		t.Fatalf("install/info 失败不应阻断安装: %v", err)
	}
	sp := instSystemParams(t, d.instBody)
	if _, has := sp["signatureConfirmation"]; has {
		t.Errorf("info 失败时不应伪造 confirmation: %v", sp)
	}
}

// 签名摘要：供 pipeline 明示风险（未签名/自签无效）。
func TestInstallSignature_ReportsStatus(t *testing.T) {
	_ = newFakeSigDaemon(t, sigInfoUnsigned, false)
	st, reason, need, err := InstallSignature(context.Background(), fpkStaged())
	if err != nil || !need || st != "unsigned" || reason != "signature missing" {
		t.Fatalf("签名摘要不符: st=%q reason=%q need=%v err=%v", st, reason, need, err)
	}
}

// DepBlocker 兼容平台不同接口的字段命名（appName / name / app）。
func TestDepBlocker_UnmarshalFieldAliases(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`{"appName":"a1","status":"running"}`, "a1"},
		{`{"name":"a2","status":"running"}`, "a2"},
		{`{"app":"a3","status":"running"}`, "a3"},
	}
	for _, c := range cases {
		var d DepBlocker
		if err := json.Unmarshal([]byte(c.raw), &d); err != nil {
			t.Fatalf("%s: %v", c.raw, err)
		}
		if d.AppName != c.want {
			t.Errorf("%s: AppName=%q want %q", c.raw, d.AppName, c.want)
		}
		if d.DisplayName != c.want {
			t.Errorf("%s: DisplayName 应回落为 %q，实际 %q", c.raw, c.want, d.DisplayName)
		}
	}
}
