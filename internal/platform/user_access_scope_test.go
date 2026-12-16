//go:build linux

package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// newScopeInfoDaemon 返回同时响应 install/info 与 update/info 的假 daemon。
func newScopeInfoDaemon(t *testing.T, wizardInfoJSON string) {
	t.Helper()
	mux := http.NewServeMux()
	h := func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"msg":"","data":{"wizardInfo":%s}}`, wizardInfoJSON)
	}
	mux.HandleFunc("/rpc/v1/install/info", h)
	mux.HandleFunc("/rpc/v1/update/info", h)
	lis, err := net.Listen("unix", t.TempDir()+"/fake-scope.sock")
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
}

func TestWizardScopesParsedAndCarried(t *testing.T) {
	raw := `{"wizardInfo":{"appName":"x","hasWizard":false,"apiScope":["trim.file.userAccess","trim.app.center"],"oldApiScope":["trim.app.center"]}}`
	var info infoResponse
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	if !ScopeContains(info.WizardInfo.APIScope, UserAccessScope) {
		t.Fatalf("apiScope 未解析: %+v", info.WizardInfo)
	}
	if len(info.WizardInfo.OldAPIScope) != 1 || info.WizardInfo.OldAPIScope[0] != "trim.app.center" {
		t.Fatalf("oldApiScope 未解析: %+v", info.WizardInfo)
	}

	newScopeInfoDaemon(t, `{"installedVolumeID":1,"hasWizard":false,"apiScope":["trim.file.userAccess"],"oldApiScope":[]}`)
	staged := &StagedPackage{AppName: "x", Version: "2.0.0", PackageType: "fpk", Installed: true}
	wz, err := FetchWizard(context.Background(), staged)
	if err != nil {
		t.Fatalf("FetchWizard: %v", err)
	}
	if !ScopeContains(wz.APIScope, UserAccessScope) || len(wz.OldAPIScope) != 0 {
		t.Fatalf("FetchWizard 未带 scope: %+v", wz)
	}
	wz2, _, _, err := AutoFillParamsWithWizard(context.Background(), staged)
	if err != nil {
		t.Fatalf("AutoFillParamsWithWizard: %v", err)
	}
	if !ScopeContains(wz2.APIScope, UserAccessScope) {
		t.Fatalf("AutoFillParamsWithWizard 未带 scope: %+v", wz2)
	}
	cw, err := FetchCloudWizard(context.Background(), "x", "2.0.0")
	if err != nil {
		t.Fatalf("FetchCloudWizard: %v", err)
	}
	if !ScopeContains(cw.APIScope, UserAccessScope) {
		t.Fatalf("FetchCloudWizard 未带 scope: %+v", cw)
	}
}

func TestWizardRequiredErrorDetailIncludesScopes(t *testing.T) {
	e := &WizardRequiredError{
		App: "demo", Version: "1.2.3",
		APIScope: []string{UserAccessScope}, OldAPIScope: []string{"trim.app.center"},
	}
	d := e.ErrorDetail()
	if d["kind"] != "wizard_required" {
		t.Fatalf("kind = %v", d["kind"])
	}
	w, _ := d["wizard"].(map[string]any)
	if w == nil {
		t.Fatal("detail.wizard 缺失")
	}
	for _, k := range []string{"appname", "version", "has_wizard", "api_scope", "old_api_scope"} {
		if _, ok := w[k]; !ok {
			t.Errorf("wizard 缺少字段 %s: %v", k, w)
		}
	}
	if got, _ := w["api_scope"].([]string); len(got) != 1 || got[0] != UserAccessScope {
		t.Errorf("api_scope = %v", w["api_scope"])
	}
	if got, _ := w["old_api_scope"].([]string); len(got) != 1 || got[0] != "trim.app.center" {
		t.Errorf("old_api_scope = %v", w["old_api_scope"])
	}
	// nil scope 也必须给出字段（空数组）
	w2 := (&WizardRequiredError{App: "x", Version: "1"}).ErrorDetail()["wizard"].(map[string]any)
	for _, k := range []string{"api_scope", "old_api_scope"} {
		v, ok := w2[k].([]string)
		if !ok || v == nil || len(v) != 0 {
			t.Errorf("%s 应为非 nil 空切片，实际 %#v", k, w2[k])
		}
	}
}

func TestNeedsUserAccessScope(t *testing.T) {
	if !NeedsUserAccessScope([]string{UserAccessScope}, nil) {
		t.Error("新增 userAccess scope 应判定需要决策")
	}
	if NeedsUserAccessScope([]string{UserAccessScope}, []string{UserAccessScope}) {
		t.Error("旧版已有 userAccess scope 不应判定新增")
	}
	if NeedsUserAccessScope([]string{"trim.app.center"}, nil) {
		t.Error("无 userAccess scope 不应判定新增")
	}
}

func TestInstallFpkWithScopeWritesDecision(t *testing.T) {
	yes, no := true, false
	// true 决策 → apiScope 写入 true
	d := newFakeInstallDaemon(t)
	if err := InstallFpkWithScope(context.Background(), fpkStaged(), 1, true, nil, &yes, nil); err != nil {
		t.Fatalf("InstallFpkWithScope(true): %v", err)
	}
	sp := instSystemParams(t, d.instBody)
	asc, _ := sp["apiScope"].(map[string]any)
	if asc == nil || asc[UserAccessScope] != true {
		t.Fatalf("apiScope 应含 %s=true，实际 %v", UserAccessScope, sp["apiScope"])
	}
	// false 决策必须显式写入 false（拒绝授权）
	d2 := newFakeInstallDaemon(t)
	if err := InstallFpkWithScope(context.Background(), fpkStaged(), 1, true, nil, &no, nil); err != nil {
		t.Fatalf("InstallFpkWithScope(false): %v", err)
	}
	sp2 := instSystemParams(t, d2.instBody)
	asc2, _ := sp2["apiScope"].(map[string]any)
	if asc2 == nil || asc2[UserAccessScope] != false {
		t.Fatalf("apiScope 应显式含 %s=false，实际 %v", UserAccessScope, sp2["apiScope"])
	}
	// 未传决策（旧入口）→ 保持原行为：不写 apiScope
	d3 := newFakeInstallDaemon(t)
	if err := InstallFpk(context.Background(), fpkStaged(), 1, true, nil, nil); err != nil {
		t.Fatalf("InstallFpk: %v", err)
	}
	sp3 := instSystemParams(t, d3.instBody)
	if _, exists := sp3["apiScope"]; exists {
		t.Fatalf("未传决策不得默认写入 apiScope: %v", sp3["apiScope"])
	}
}

func TestInstallCloudWithScopeWritesDecision(t *testing.T) {
	yes := true
	d, _ := newFakeCloudDaemon(t)
	err := InstallCloudWithScope(context.Background(), "homebox", "188", "0.1.1", 1, true, nil, &yes, nil)
	if err != nil {
		t.Fatalf("InstallCloudWithScope: %v", err)
	}
	sp, _ := d.instBody["systemParameters"].(map[string]any)
	asc, _ := sp["apiScope"].(map[string]any)
	if asc == nil || asc[UserAccessScope] != true {
		t.Fatalf("InstallCloud apiScope 不符: %v", sp["apiScope"])
	}
	// 未传决策 → 保留原空 map 行为（不默认授权）
	d2, _ := newFakeCloudDaemon(t)
	if err := InstallCloud(context.Background(), "homebox", "188", "0.1.1", 1, true, nil, nil); err != nil {
		t.Fatalf("InstallCloud: %v", err)
	}
	sp2, _ := d2.instBody["systemParameters"].(map[string]any)
	asc2, ok := sp2["apiScope"].(map[string]any)
	if !ok || len(asc2) != 0 {
		t.Fatalf("未传决策应保留空 apiScope map，实际 %v", sp2["apiScope"])
	}
}

func TestUpgradeFpk_NewUserAccessScopeRequiresDecision(t *testing.T) {
	const wi = `{"appName":"demo-app","installedVolumeID":1,"hasWizard":false,"apiScope":["trim.file.userAccess"],"oldApiScope":[]}`
	staged := &StagedPackage{AppName: "demo-app", Version: "2.0.0", PackageType: "fpk", Installed: true}
	d := newFakeUpgradeDaemon(t, wi)
	err := UpgradeFpk(context.Background(), staged, nil, nil)
	var we *WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("新增 userAccess scope 且未给决策应返回 WizardRequiredError，实际 %v", err)
	}
	if atomic.LoadInt32(&d.updCalls) != 0 {
		t.Fatal("未确认授权前不得提交 update/task")
	}
	if got := NormalizeScopes(we.APIScope); len(got) != 1 || got[0] != UserAccessScope {
		t.Fatalf("APIScope = %v", we.APIScope)
	}
	detail := we.ErrorDetail()
	w := detail["wizard"].(map[string]any)
	if got, _ := w["api_scope"].([]string); len(got) != 1 || got[0] != UserAccessScope {
		t.Fatalf("detail.wizard.api_scope = %v", w["api_scope"])
	}
	if got, _ := w["old_api_scope"].([]string); got == nil || len(got) != 0 {
		t.Fatalf("detail.wizard.old_api_scope = %#v", w["old_api_scope"])
	}
	// 明确决策 → 提交 update/task 并写入 apiScope
	yes := true
	if err := UpgradeFpkWithScope(context.Background(), staged, nil, &yes, nil); err != nil {
		t.Fatalf("UpgradeFpkWithScope(true): %v", err)
	}
	sp, _ := d.updBody["systemParameters"].(map[string]any)
	asc, _ := sp["apiScope"].(map[string]any)
	if asc == nil || asc[UserAccessScope] != true {
		t.Fatalf("apiScope 不符: %v", sp["apiScope"])
	}
}

func TestUpgradeFpk_OldScopeAlreadyPresent_NoDecisionNeeded(t *testing.T) {
	const wi = `{"installedVolumeID":1,"hasWizard":false,"apiScope":["trim.file.userAccess"],"oldApiScope":["trim.file.userAccess"]}`
	staged := &StagedPackage{AppName: "demo-app", Version: "2.0.0", PackageType: "fpk", Installed: true}
	d := newFakeUpgradeDaemon(t, wi)
	if err := UpgradeFpk(context.Background(), staged, nil, nil); err != nil {
		t.Fatalf("旧版已含 userAccess scope 不应要求确认: %v", err)
	}
	sp, _ := d.updBody["systemParameters"].(map[string]any)
	if _, exists := sp["apiScope"]; exists {
		t.Fatalf("未传决策不得写入 apiScope: %v", sp["apiScope"])
	}
}

func TestUpgradeFpk_MissingWizardCarriesScopes(t *testing.T) {
	const wi = `{"installedVolumeID":1,"hasWizard":true,"apiScope":["trim.file.userAccess"],"oldApiScope":[],"wizardContent":[{"items":[{"type":"checkbox","field":"ack","rules":[{"required":true}]}]}]}`
	staged := &StagedPackage{AppName: "demo-app", Version: "2.0.0", PackageType: "fpk", Installed: true}
	d := newFakeUpgradeDaemon(t, wi)
	err := UpgradeFpk(context.Background(), staged, nil, nil)
	var we *WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("应返回 WizardRequiredError，实际 %v", err)
	}
	if len(we.Missing) != 1 || we.Missing[0] != "ack" {
		t.Fatalf("Missing = %v", we.Missing)
	}
	if !ScopeContains(we.APIScope, UserAccessScope) {
		t.Fatalf("有缺项时也必须带 APIScope: %+v", we)
	}
	if atomic.LoadInt32(&d.updCalls) != 0 {
		t.Fatal("缺项不得提交 update/task")
	}
}

func TestUpgradeCloud_NewUserAccessScopeRequiresDecision(t *testing.T) {
	d := newFakeCloudUpg(t)
	d.wizardInfo = map[string]any{
		"installedVolumeID": 1,
		"apiScope":          []any{UserAccessScope},
		"oldApiScope":       []any{},
	}
	err := UpgradeCloud(context.Background(), "demo", "188", "2.0.0", nil, nil)
	var we *WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("应返回 WizardRequiredError，实际 %v", err)
	}
	if len(we.Missing) != 0 {
		t.Fatalf("无缺项时 Missing 应为空: %v", we.Missing)
	}
	if atomic.LoadInt32(&d.taskCalls) != 0 {
		t.Fatal("未给决策前不得提交 update/task")
	}
	w := we.ErrorDetail()["wizard"].(map[string]any)
	if got, _ := w["api_scope"].([]string); len(got) != 1 || got[0] != UserAccessScope {
		t.Fatalf("wizard.api_scope = %v", w["api_scope"])
	}
	if _, has := w["old_api_scope"]; !has {
		t.Fatal("wizard.old_api_scope 缺失")
	}
	no := false
	if err := UpgradeCloudWithScope(context.Background(), "demo", "188", "2.0.0", nil, &no, nil); err != nil {
		t.Fatalf("UpgradeCloudWithScope(false): %v", err)
	}
	sp, _ := d.taskBody["systemParameters"].(map[string]any)
	asc, _ := sp["apiScope"].(map[string]any)
	if asc == nil || asc[UserAccessScope] != false {
		t.Fatalf("apiScope 应显式 false，实际 %v", sp["apiScope"])
	}
}

func TestUpgradeCloud_OldScopeAlreadyPresent_NoDecisionNeeded(t *testing.T) {
	d := newFakeCloudUpg(t)
	d.wizardInfo = map[string]any{
		"installedVolumeID": 1,
		"apiScope":          []any{UserAccessScope},
		"oldApiScope":       []any{UserAccessScope},
	}
	if err := UpgradeCloud(context.Background(), "demo", "188", "2.0.0", nil, nil); err != nil {
		t.Fatalf("旧版已含 userAccess scope 不应要求确认: %v", err)
	}
	sp, _ := d.taskBody["systemParameters"].(map[string]any)
	if _, exists := sp["apiScope"]; exists {
		t.Fatalf("未传决策不得写入 apiScope: %v", sp["apiScope"])
	}
}
