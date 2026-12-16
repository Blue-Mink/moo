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
	"strings"
	"sync/atomic"
	"testing"
)

func TestNeedsUserAccessScope0681Blind(t *testing.T) {
	cases := []struct {
		name     string
		newScope []string
		oldScope []string
		want     bool
	}{
		{"nil/nil", nil, nil, false},
		{"empty/empty", []string{}, []string{}, false},
		{"new-only", []string{UserAccessScope}, nil, true},
		{"new-with-others", []string{"trim.app.center", UserAccessScope}, nil, true},
		{"new-whitespace-padded", []string{"  " + UserAccessScope + "\t"}, nil, true},
		{"new-duplicated", []string{UserAccessScope, UserAccessScope}, nil, true},
		{"old-same", []string{UserAccessScope}, []string{UserAccessScope}, false},
		{"old-same-whitespace", []string{UserAccessScope}, []string{" " + UserAccessScope + " "}, false},
		{"old-different-only", []string{UserAccessScope}, []string{"trim.app.center"}, true},
		{"old-has-only", []string{"trim.app.center"}, []string{UserAccessScope}, false},
		{"case-mismatch-new", []string{"trim.file.useraccess"}, nil, false},
		{"empty-entries-ignored", []string{"", "  "}, []string{""}, false},
		{"new-empty-strings-plus-scope", []string{"", UserAccessScope}, []string{""}, true},
	}
	for _, c := range cases {
		if got := NeedsUserAccessScope(c.newScope, c.oldScope); got != c.want {
			t.Errorf("%s: NeedsUserAccessScope(%q,%q)=%v want %v", c.name, c.newScope, c.oldScope, got, c.want)
		}
	}
}

func TestScopeContains0681Blind(t *testing.T) {
	if ScopeContains(nil, UserAccessScope) {
		t.Error("nil 列表不应命中")
	}
	if ScopeContains([]string{}, UserAccessScope) {
		t.Error("空列表不应命中")
	}
	if !ScopeContains([]string{"  ", "\t" + UserAccessScope + "\n"}, UserAccessScope) {
		t.Error("应忽略首尾空白后命中")
	}
	if ScopeContains([]string{"TRIM.FILE.USERACCESS"}, UserAccessScope) {
		t.Error("scope 比较应大小写敏感")
	}
	if ScopeContains([]string{UserAccessScope + ".extra"}, UserAccessScope) {
		t.Error("前缀不应误命中")
	}
}

func TestNormalizeScopes0681Blind(t *testing.T) {
	got := NormalizeScopes(nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("nil 应转非 nil 空切片: %#v", got)
	}
	in := []string{" a ", "", "  ", "\tb\t", "a", "c"}
	out := NormalizeScopes(in)
	want := []string{"a", "b", "a", "c"}
	if len(out) != len(want) {
		t.Fatalf("NormalizeScopes=%q want %q", out, want)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Fatalf("NormalizeScopes=%q want %q", out, want)
		}
	}
	// 不修改输入切片
	if in[0] != " a " {
		t.Fatalf("输入切片被就地修改: %q", in)
	}
}

func TestApplyAPIScope0681Blind(t *testing.T) {
	// nil + keepEmpty=false → 不写 key
	m1 := map[string]any{}
	applyAPIScope(m1, nil, false)
	if _, ok := m1["apiScope"]; ok {
		t.Fatalf("nil 且 keepEmpty=false 不应写 apiScope: %v", m1)
	}
	// nil + keepEmpty=true → 空 map
	m2 := map[string]any{}
	applyAPIScope(m2, nil, true)
	asc, ok := m2["apiScope"].(map[string]any)
	if !ok || asc == nil || len(asc) != 0 {
		t.Fatalf("nil 且 keepEmpty=true 应写空 map: %#v", m2["apiScope"])
	}
	// true / false
	yes, no := true, false
	m3 := map[string]any{}
	applyAPIScope(m3, &yes, false)
	asc3, _ := m3["apiScope"].(map[string]any)
	if len(asc3) != 1 || asc3[UserAccessScope] != true {
		t.Fatalf("true 决策写入不符: %v", m3["apiScope"])
	}
	m4 := map[string]any{}
	applyAPIScope(m4, &no, true)
	asc4, _ := m4["apiScope"].(map[string]any)
	if len(asc4) != 1 || asc4[UserAccessScope] != false {
		t.Fatalf("false 决策写入不符: %v", m4["apiScope"])
	}
}

func TestWizardRequiredErrorDetail0681Blind(t *testing.T) {
	// Content 为空：wizard map 仍齐全且不含 content
	e := &WizardRequiredError{App: "demo", Version: "2.0.0", APIScope: []string{" a ", ""}}
	d := e.ErrorDetail()
	if d["kind"] != "wizard_required" || d["appname"] != "demo" || d["version"] != "2.0.0" {
		t.Fatalf("detail 头部字段不符: %v", d)
	}
	missing, ok := d["missing"].([]string)
	if !ok || missing == nil || len(missing) != 0 {
		t.Fatalf("missing 应为非 nil 空切片: %#v", d["missing"])
	}
	w, ok := d["wizard"].(map[string]any)
	if !ok {
		t.Fatalf("wizard map 缺失: %v", d)
	}
	if _, has := w["content"]; has {
		t.Fatalf("Content 为空时不应带 content 键: %v", w)
	}
	if w["has_wizard"] != true {
		t.Fatalf("has_wizard 应为 true: %v", w)
	}
	asc, _ := w["api_scope"].([]string)
	if len(asc) != 1 || asc[0] != "a" {
		t.Fatalf("api_scope 应规范化: %#v", w["api_scope"])
	}
	old, ok := w["old_api_scope"].([]string)
	if !ok || old == nil || len(old) != 0 {
		t.Fatalf("old_api_scope 应为非 nil 空切片: %#v", w["old_api_scope"])
	}
	// 非法 JSON Content：不报错、不写 content
	e2 := &WizardRequiredError{App: "x", Version: "1", Content: json.RawMessage(`{bad`)}
	w2 := e2.ErrorDetail()["wizard"].(map[string]any)
	if _, has := w2["content"]; has {
		t.Fatalf("非法 JSON content 应被忽略: %v", w2)
	}
	// 合法 JSON Content：解析后放入 content
	e3 := &WizardRequiredError{App: "x", Version: "1", Content: json.RawMessage(`[{"items":[]}]`), Missing: []string{"ack"}}
	d3 := e3.ErrorDetail()
	if m, _ := d3["missing"].([]string); len(m) != 1 || m[0] != "ack" {
		t.Fatalf("missing 透传不符: %#v", d3["missing"])
	}
	w3 := d3["wizard"].(map[string]any)
	if _, has := w3["content"]; !has {
		t.Fatalf("合法 JSON content 应写入 wizard: %v", w3)
	}
	if !strings.Contains(e.Error(), "升级确认") || !strings.Contains(e3.Error(), "ack") {
		t.Fatalf("Error 文案不符: %q / %q", e.Error(), e3.Error())
	}
}

func TestInstallFpkWithScopeNil0681Blind(t *testing.T) {
	d := newFakeInstallDaemon(t)
	if err := InstallFpkWithScope(context.Background(), fpkStaged(), 1, false, nil, nil, nil); err != nil {
		t.Fatalf("InstallFpkWithScope(nil): %v", err)
	}
	sp := instSystemParams(t, d.instBody)
	if _, exists := sp["apiScope"]; exists {
		t.Fatalf("nil 决策不得写 apiScope: %v", sp["apiScope"])
	}
	if sp["immediateStart"] != false {
		t.Errorf("immediateStart 应透传 false，实际 %v", sp["immediateStart"])
	}
	if sp["installVolumeID"] != float64(1) || sp["dataVolumeId"] != float64(1) {
		t.Errorf("卷字段不符: %v", sp)
	}
}

func TestInstallCloudWithScopeFalseNil0681Blind(t *testing.T) {
	no := false
	d, _ := newFakeCloudDaemon(t)
	if err := InstallCloudWithScope(context.Background(), "homebox", "188", "0.1.1", 1, true, nil, &no, nil); err != nil {
		t.Fatalf("InstallCloudWithScope(false): %v", err)
	}
	sp, _ := d.instBody["systemParameters"].(map[string]any)
	asc, _ := sp["apiScope"].(map[string]any)
	if len(asc) != 1 || asc[UserAccessScope] != false {
		t.Fatalf("false 决策应显式写入: %v", sp["apiScope"])
	}
	d2, _ := newFakeCloudDaemon(t)
	if err := InstallCloudWithScope(context.Background(), "homebox", "188", "0.1.1", 1, false, nil, nil, nil); err != nil {
		t.Fatalf("InstallCloudWithScope(nil): %v", err)
	}
	sp2, _ := d2.instBody["systemParameters"].(map[string]any)
	asc2, ok := sp2["apiScope"].(map[string]any)
	if !ok || asc2 == nil || len(asc2) != 0 {
		t.Fatalf("nil 决策应保持空 apiScope map: %#v", sp2["apiScope"])
	}
}

func TestUpgradeFpkScopeBlind0681(t *testing.T) {
	const newScopeWI = `{"appName":"demo-app","installedVolumeID":1,"hasWizard":false,"apiScope":["trim.file.userAccess"],"oldApiScope":[]}`
	const oldScopeWI = `{"appName":"demo-app","installedVolumeID":1,"hasWizard":false,"apiScope":["trim.file.userAccess"],"oldApiScope":["trim.file.userAccess"]}`
	staged := &StagedPackage{AppName: "demo-app", Version: "2.0.0", PackageType: "fpk", Installed: true}

	// 新 scope + 显式 false 决策 → 提交并写入 false
	d := newFakeUpgradeDaemon(t, newScopeWI)
	no := false
	if err := UpgradeFpkWithScope(context.Background(), staged, nil, &no, nil); err != nil {
		t.Fatalf("UpgradeFpkWithScope(false): %v", err)
	}
	if atomic.LoadInt32(&d.updCalls) != 1 {
		t.Fatalf("update/task 调用次数=%d", d.updCalls)
	}
	sp, _ := d.updBody["systemParameters"].(map[string]any)
	asc, _ := sp["apiScope"].(map[string]any)
	if len(asc) != 1 || asc[UserAccessScope] != false {
		t.Fatalf("apiScope 应显式 false: %v", sp["apiScope"])
	}

	// 旧版已有 scope + 显式 true 决策 → 不弹确认且照实写入 true
	d2 := newFakeUpgradeDaemon(t, oldScopeWI)
	yes := true
	if err := UpgradeFpkWithScope(context.Background(), staged, nil, &yes, nil); err != nil {
		t.Fatalf("旧版已有 scope 且给决策应成功: %v", err)
	}
	if atomic.LoadInt32(&d2.updCalls) != 1 {
		t.Fatalf("update/task 调用次数=%d", d2.updCalls)
	}
	sp2, _ := d2.updBody["systemParameters"].(map[string]any)
	asc2, _ := sp2["apiScope"].(map[string]any)
	if len(asc2) != 1 || asc2[UserAccessScope] != true {
		t.Fatalf("apiScope 应显式 true: %v", sp2["apiScope"])
	}

	// 缺向导必填项 + 新增 scope：同时带 Missing 与新旧 scope
	const missingWI = `{"appName":"demo-app","installedVolumeID":1,"hasWizard":true,"apiScope":["trim.file.userAccess"],"oldApiScope":["trim.app.center"],"wizardContent":[{"items":[{"type":"checkbox","field":"ack","rules":[{"required":true}]}]}]}`
	d3 := newFakeUpgradeDaemon(t, missingWI)
	err := UpgradeFpk(context.Background(), staged, nil, nil)
	var we *WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("应返回 WizardRequiredError，实际 %v", err)
	}
	if len(we.Missing) != 1 || we.Missing[0] != "ack" {
		t.Fatalf("Missing = %v", we.Missing)
	}
	if !ScopeContains(we.APIScope, UserAccessScope) || !ScopeContains(we.OldAPIScope, "trim.app.center") {
		t.Fatalf("新旧 scope 未同时带回: new=%v old=%v", we.APIScope, we.OldAPIScope)
	}
	w := we.ErrorDetail()["wizard"].(map[string]any)
	if _, has := w["content"]; !has {
		t.Fatalf("有向导定义时应带 content: %v", w)
	}
	if got, _ := w["old_api_scope"].([]string); len(got) != 1 || got[0] != "trim.app.center" {
		t.Fatalf("wizard.old_api_scope = %#v", w["old_api_scope"])
	}
	if atomic.LoadInt32(&d3.updCalls) != 0 {
		t.Fatal("缺项不得提交 update/task")
	}
}

func TestUpgradeCloudScopeBlind0681(t *testing.T) {
	// 缺向导必填项 + 新增 scope：同时带 Missing 与新旧 scope，不提交任务
	d := newFakeCloudUpg(t)
	d.wizardInfo = wizardWithRequiredCheckbox()
	d.wizardInfo["apiScope"] = []any{UserAccessScope}
	d.wizardInfo["oldApiScope"] = []any{"trim.app.center"}
	err := UpgradeCloud(context.Background(), "motrix", "340", "2.0.3", nil, nil)
	var we *WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("应返回 WizardRequiredError，实际 %v", err)
	}
	if len(we.Missing) != 1 || we.Missing[0] != "wizard_upgrade_acknowledged" {
		t.Fatalf("Missing = %v", we.Missing)
	}
	if !ScopeContains(we.APIScope, UserAccessScope) || !ScopeContains(we.OldAPIScope, "trim.app.center") {
		t.Fatalf("scope 未同时带回: new=%v old=%v", we.APIScope, we.OldAPIScope)
	}
	if atomic.LoadInt32(&d.taskCalls) != 0 {
		t.Fatal("缺项不得提交 update/task")
	}
	// 补齐必填项 + 显式 true 决策 → 提交并写入 true
	yes := true
	params := []WizardParam{{Key: "wizard_upgrade_acknowledged", Value: "true"}}
	if err := UpgradeCloudWithScope(context.Background(), "motrix", "340", "2.0.3", params, &yes, nil); err != nil {
		t.Fatalf("UpgradeCloudWithScope(true+params): %v", err)
	}
	if atomic.LoadInt32(&d.taskCalls) != 1 {
		t.Fatalf("update/task 调用次数=%d", d.taskCalls)
	}
	sp, _ := d.taskBody["systemParameters"].(map[string]any)
	asc, _ := sp["apiScope"].(map[string]any)
	if len(asc) != 1 || asc[UserAccessScope] != true {
		t.Fatalf("apiScope 应显式 true: %v", sp["apiScope"])
	}

	// 旧版已有 scope + 显式 false 决策 → 不弹确认，照实写入 false
	d2 := newFakeCloudUpg(t)
	d2.wizardInfo = map[string]any{
		"installedVolumeID": 1,
		"apiScope":          []any{UserAccessScope},
		"oldApiScope":       []any{UserAccessScope},
	}
	no := false
	if err := UpgradeCloudWithScope(context.Background(), "demo", "188", "2.0.0", nil, &no, nil); err != nil {
		t.Fatalf("旧版已有 scope 且给决策应成功: %v", err)
	}
	sp2, _ := d2.taskBody["systemParameters"].(map[string]any)
	asc2, _ := sp2["apiScope"].(map[string]any)
	if len(asc2) != 1 || asc2[UserAccessScope] != false {
		t.Fatalf("apiScope 应显式 false: %v", sp2["apiScope"])
	}
}

type fakeStagedScopeDaemon0681 struct {
	instBody  map[string]any
	updBody   map[string]any
	instCalls int32
	updCalls  int32
}

func newStagedScopeDaemon0681(t *testing.T, wizardInfo string) *fakeStagedScopeDaemon0681 {
	t.Helper()
	d := &fakeStagedScopeDaemon0681{}
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/v1/install/info", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"wizardInfo":{"hasWizard":false}}}`)
	})
	mux.HandleFunc("/rpc/v1/update/info", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"data":{"wizardInfo":%s}}`, wizardInfo)
	})
	mux.HandleFunc("/rpc/v1/install/task", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&d.instCalls, 1)
		_ = json.NewDecoder(r.Body).Decode(&d.instBody)
		fmt.Fprint(w, `{"code":0,"data":{"taskId":"t-1"}}`)
	})
	mux.HandleFunc("/rpc/v1/update/task", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&d.updCalls, 1)
		_ = json.NewDecoder(r.Body).Decode(&d.updBody)
		fmt.Fprint(w, `{"code":0,"data":{"taskId":"t-2"}}`)
	})
	mux.HandleFunc("/rpc/v1/common/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"status":2,"progress":100}}`)
	})
	mux.HandleFunc("/rpc/v1/app/installed", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"total":1,"list":[{"appName":"demo-app","version":"2.0.0","status":"running"}]}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})
	lis, err := net.Listen("unix", t.TempDir()+"/staged-scope.sock")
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

func TestInstallStagedWithScope0681Blind(t *testing.T) {
	fresh := &StagedPackage{AppName: "demo-app", Version: "1.0.0", PackageType: "fpk", Installed: false}
	// nil 决策 → 不写 apiScope
	d := newStagedScopeDaemon0681(t, `{"installedVolumeID":1}`)
	if err := InstallStagedWithScope(context.Background(), fresh, nil, 1, true, nil, nil); err != nil {
		t.Fatalf("InstallStagedWithScope(nil): %v", err)
	}
	if atomic.LoadInt32(&d.instCalls) != 1 {
		t.Fatalf("install/task 次数=%d", d.instCalls)
	}
	sp, _ := d.instBody["systemParameters"].(map[string]any)
	if _, exists := sp["apiScope"]; exists {
		t.Fatalf("nil 决策不得写 apiScope: %v", sp["apiScope"])
	}
	if sp["immediateStart"] != true {
		t.Errorf("immediateStart=%v", sp["immediateStart"])
	}
	// true 决策 → 写入 true
	yes := true
	d2 := newStagedScopeDaemon0681(t, `{"installedVolumeID":1}`)
	if err := InstallStagedWithScope(context.Background(), fresh, nil, 1, false, &yes, nil); err != nil {
		t.Fatalf("InstallStagedWithScope(true): %v", err)
	}
	sp2, _ := d2.instBody["systemParameters"].(map[string]any)
	asc, _ := sp2["apiScope"].(map[string]any)
	if len(asc) != 1 || asc[UserAccessScope] != true {
		t.Fatalf("apiScope 应含 true: %v", sp2["apiScope"])
	}
	// 已装 + 新增 scope 未决策 → WizardRequiredError，不提交 update/task
	inst := &StagedPackage{AppName: "demo-app", Version: "2.0.0", PackageType: "fpk", Installed: true}
	d3 := newStagedScopeDaemon0681(t, `{"installedVolumeID":1,"hasWizard":false,"apiScope":["trim.file.userAccess"],"oldApiScope":[]}`)
	err := InstallStagedWithScope(context.Background(), inst, nil, 1, false, nil, nil)
	var we *WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("应返回 WizardRequiredError，实际 %v", err)
	}
	if atomic.LoadInt32(&d3.updCalls) != 0 {
		t.Fatal("未决策前不得提交 update/task")
	}
}
