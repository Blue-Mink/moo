//go:build linux

package platform

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// 0.6.609：社区 FPK 更新（update/task）必须按平台要求回传签名确认指纹，
// 否则 fnOS 1.2.1202 以 10900 拒绝（2026-12-07 实测）。

func TestPackageVerificationSignatureConfirmation(t *testing.T) {
	cases := []struct {
		name string
		pv   packageVerification
		want string
		ok   bool
	}{
		{"无需确认", packageVerification{Status: "verified"}, "", true},
		{"未签名给指纹", packageVerification{Status: "unsigned", Fingerprint: "fp-1", RequiresConfirmation: true}, "fp-1", true},
		{"要求确认但无指纹", packageVerification{Status: "unsigned", RequiresConfirmation: true}, "", false},
	}
	for _, c := range cases {
		got, ok := c.pv.signatureConfirmation()
		if got != c.want || ok != c.ok {
			t.Fatalf("%s: got (%q,%v) want (%q,%v)", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestUpdateInfoParsesTopLevelPackageVerification(t *testing.T) {
	raw := `{"wizardInfo":{"installedVolumeID":3},"packageVerification":{"status":"unsigned","reason":"signature_missing","fingerprint":"sha256:abc","requiresConfirmation":true}}`
	var info infoResponse
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	if info.WizardInfo.InstalledVolumeID != 3 || info.PackageVerification.Fingerprint != "sha256:abc" || !info.PackageVerification.RequiresConfirmation {
		t.Fatalf("解析错误: %+v", info)
	}
}

type sigDaemon struct {
	mu   sync.Mutex
	body map[string]any
}

func newSigDaemon(t *testing.T, pvJSON string) *sigDaemon {
	t.Helper()
	d := &sigDaemon{}
	mux := http.NewServeMux()
	mux.HandleFunc(routeUpdateInfo, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":0,"msg":"","data":{"wizardInfo":{"installedVolumeID":2,"hasWizard":false},"packageVerification":`+pvJSON+`}}`)
	})
	mux.HandleFunc(routeUpdateTask, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		d.mu.Lock()
		d.body = m
		d.mu.Unlock()
		io.WriteString(w, `{"code":0,"msg":"","data":{"taskId":"t-sig"}}`)
	})
	mux.HandleFunc(routeCommonStatus, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":0,"msg":"","data":{"status":2,"progress":100}}`)
	})
	lis, err := net.Listen("unix", t.TempDir()+"/sig.sock")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)
	orig := daemonSocket
	daemonSocket = lis.Addr().String()
	t.Cleanup(func() { daemonSocket = orig })
	return d
}

func (d *sigDaemon) submitted() map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.body
}

func TestUpgradeFpkSendsSignatureConfirmation(t *testing.T) {
	d := newSigDaemon(t, `{"status":"unsigned","fingerprint":"fp-609","requiresConfirmation":true}`)
	staged := &StagedPackage{AppName: "demo", Version: "1.0.1", PackageType: "fpk", Installed: true}
	if err := UpgradeFpk(context.Background(), staged, nil, nil); err != nil {
		t.Fatalf("UpgradeFpk err=%v", err)
	}
	body := d.submitted()
	if body == nil {
		t.Fatal("未提交 update/task")
	}
	sp, _ := body["systemParameters"].(map[string]any)
	if sp == nil || sp["signatureConfirmation"] != "fp-609" {
		t.Fatalf("systemParameters 缺签名确认: %+v", sp)
	}
}

func TestUpgradeFpkAbortsWithoutFingerprint(t *testing.T) {
	d := newSigDaemon(t, `{"status":"unsigned","requiresConfirmation":true}`)
	staged := &StagedPackage{AppName: "demo", Version: "1.0.1", PackageType: "fpk", Installed: true}
	err := UpgradeFpk(context.Background(), staged, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "签名需要人工确认") {
		t.Fatalf("应中止并给出可读原因，err=%v", err)
	}
	if d.submitted() != nil {
		t.Fatal("不得提交 update/task")
	}
}
