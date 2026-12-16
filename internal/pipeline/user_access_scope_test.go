package pipeline

import (
	"errors"
	"strings"
	"testing"

	"moo/internal/platform"
)

func TestScopeWizardRequired(t *testing.T) {
	installed := &platform.StagedPackage{AppName: "demo", Version: "2.0.0", Installed: true}
	fresh := &platform.StagedPackage{AppName: "demo", Version: "1.0.0", Installed: false}
	newScope := &platform.AppWizard{
		Version: "2.0.0", APIScope: []string{platform.UserAccessScope},
	}
	oldScope := &platform.AppWizard{
		Version: "2.0.0", APIScope: []string{platform.UserAccessScope},
		OldAPIScope: []string{platform.UserAccessScope},
	}
	if !scopeWizardRequired(installed, newScope, nil) {
		t.Error("升级新增 userAccess 且未给决策 → 应要求确认")
	}
	yes := true
	if scopeWizardRequired(installed, newScope, &yes) {
		t.Error("已给决策不应再要求确认")
	}
	no := false
	if scopeWizardRequired(installed, newScope, &no) {
		t.Error("已给 false 决策也不应再要求确认（由平台透传显式拒绝）")
	}
	if scopeWizardRequired(fresh, newScope, nil) {
		t.Error("新装不强制此错误（前端先取向导）")
	}
	if scopeWizardRequired(installed, oldScope, nil) {
		t.Error("旧版已含 userAccess scope 不应要求确认")
	}
}

func TestMissingWizardErrCarriesScopes(t *testing.T) {
	staged := &platform.StagedPackage{AppName: "demo", Version: "2.0.0", Installed: true}
	wz := &platform.AppWizard{
		Version: "2.0.0", Content: []byte(`{"items":[]}`),
		APIScope: []string{platform.UserAccessScope}, OldAPIScope: []string{"trim.app.center"},
	}
	err := missingWizardErr(staged, wz, nil)
	var we *platform.WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("升级路径应返回 WizardRequiredError，实际 %v", err)
	}
	detail := we.ErrorDetail()
	if detail["kind"] != "wizard_required" {
		t.Fatalf("kind = %v", detail["kind"])
	}
	w := detail["wizard"].(map[string]any)
	asc, _ := w["api_scope"].([]string)
	if len(asc) != 1 || asc[0] != platform.UserAccessScope {
		t.Fatalf("wizard.api_scope = %v", w["api_scope"])
	}
	old, _ := w["old_api_scope"].([]string)
	if len(old) != 1 || old[0] != "trim.app.center" {
		t.Fatalf("wizard.old_api_scope = %v", w["old_api_scope"])
	}
	if !strings.Contains(err.Error(), "升级确认") {
		t.Errorf("错误文案应可读: %v", err)
	}
	// 新装仍保持旧的通用错误（不升级为 wizard_required）
	fresh := &platform.StagedPackage{AppName: "demo", Version: "1.0.0", Installed: false}
	ferr := missingWizardErr(fresh, wz, []string{"x"})
	if ferr == nil || errors.As(ferr, new(*platform.WizardRequiredError)) {
		t.Fatalf("新装缺项应保持通用错误，实际 %v", ferr)
	}
}
