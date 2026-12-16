package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"moo/internal/config"
	"moo/internal/platform"
	"moo/internal/source"
)

func TestScopeWizardRequired0681Blind(t *testing.T) {
	installed := &platform.StagedPackage{AppName: "demo", Version: "2.0.0", Installed: true}
	fresh := &platform.StagedPackage{AppName: "demo", Version: "1.0.0", Installed: false}
	newScope := &platform.AppWizard{APIScope: []string{platform.UserAccessScope}}
	oldScope := &platform.AppWizard{APIScope: []string{platform.UserAccessScope}, OldAPIScope: []string{platform.UserAccessScope}}
	noScope := &platform.AppWizard{APIScope: []string{"trim.app.center"}}
	whitespace := &platform.AppWizard{APIScope: []string{"  " + platform.UserAccessScope + " "}}
	yes, no := true, false

	if scopeWizardRequired(nil, newScope, nil) {
		t.Error("nil staged 不应触发")
	}
	if scopeWizardRequired(installed, nil, nil) {
		t.Error("nil wizard 不应触发")
	}
	if !scopeWizardRequired(installed, whitespace, nil) {
		t.Error("带空白的 userAccess scope 应触发")
	}
	if scopeWizardRequired(installed, oldScope, nil) {
		t.Error("旧版已有 scope 不应触发")
	}
	if scopeWizardRequired(installed, noScope, nil) {
		t.Error("无 userAccess scope 不应触发")
	}
	if scopeWizardRequired(fresh, newScope, nil) {
		t.Error("新装不应触发（前端先取向导）")
	}
	if scopeWizardRequired(installed, newScope, &yes) || scopeWizardRequired(installed, newScope, &no) {
		t.Error("已有决策（true/false）不应再触发")
	}
	// 仅旧版有、新版去掉 → 不要求新增授权确认
	removed := &platform.AppWizard{APIScope: []string{"trim.app.center"}, OldAPIScope: []string{platform.UserAccessScope}}
	if scopeWizardRequired(installed, removed, nil) {
		t.Error("移除 scope 不应触发")
	}
}

func TestMissingWizardErr0681Blind(t *testing.T) {
	installed := &platform.StagedPackage{AppName: "demo", Version: "2.0.0", Installed: true}

	// wz 为 nil：仍返回 WizardRequiredError，字段齐全且空数组非 nil
	err := missingWizardErr(installed, nil, nil)
	var we *platform.WizardRequiredError
	if !errors.As(err, &we) {
		t.Fatalf("应返回 WizardRequiredError，实际 %v", err)
	}
	if we.App != "demo" || we.Version != "2.0.0" {
		t.Fatalf("App/Version 不符: %+v", we)
	}
	if len(we.Content) != 0 || we.APIScope != nil || we.OldAPIScope != nil {
		t.Fatalf("nil wizard 应留空字段: %+v", we)
	}
	d := we.ErrorDetail()
	miss, ok := d["missing"].([]string)
	if !ok || miss == nil || len(miss) != 0 {
		t.Fatalf("missing 应为非 nil 空切片: %#v", d["missing"])
	}
	w := d["wizard"].(map[string]any)
	if _, has := w["content"]; has {
		t.Fatalf("空 content 不应写入 wizard: %v", w)
	}
	for _, k := range []string{"api_scope", "old_api_scope"} {
		v, ok := w[k].([]string)
		if !ok || v == nil || len(v) != 0 {
			t.Errorf("%s 应为非 nil 空切片: %#v", k, w[k])
		}
	}
	if !strings.Contains(err.Error(), "升级确认") {
		t.Errorf("无缺项文案应说明授权范围变更: %v", err)
	}

	// 有缺项 + 新旧 scope + content
	wz := &platform.AppWizard{
		Content:     []byte(`{"items":[]}`),
		APIScope:    []string{platform.UserAccessScope, ""},
		OldAPIScope: []string{" trim.app.center "},
	}
	err2 := missingWizardErr(installed, wz, []string{"a", "b"})
	var we2 *platform.WizardRequiredError
	if !errors.As(err2, &we2) {
		t.Fatalf("应返回 WizardRequiredError，实际 %v", err2)
	}
	w2 := we2.ErrorDetail()["wizard"].(map[string]any)
	if asc, _ := w2["api_scope"].([]string); len(asc) != 1 || asc[0] != platform.UserAccessScope {
		t.Fatalf("api_scope 应规范化为 1 项: %#v", w2["api_scope"])
	}
	if old, _ := w2["old_api_scope"].([]string); len(old) != 1 || old[0] != "trim.app.center" {
		t.Fatalf("old_api_scope 应规范化: %#v", w2["old_api_scope"])
	}
	if _, has := w2["content"]; !has {
		t.Fatalf("content 应带入 wizard: %v", w2)
	}
	if msg, _ := we2.ErrorDetail()["missing"].([]string); len(msg) != 2 || msg[0] != "a" || msg[1] != "b" {
		t.Fatalf("missing 不符: %#v", we2.ErrorDetail()["missing"])
	}

	// 新装路径保持旧通用错误（不升级为 WizardRequiredError）
	fresh := &platform.StagedPackage{AppName: "demo", Version: "1.0.0", Installed: false}
	ferr := missingWizardErr(fresh, wz, []string{"x"})
	if ferr == nil {
		t.Fatal("新装缺项应报错")
	}
	if errors.As(ferr, new(*platform.WizardRequiredError)) {
		t.Fatalf("新装不应返回 WizardRequiredError: %v", ferr)
	}
	if !strings.Contains(ferr.Error(), "x") {
		t.Errorf("新装错误应列出缺项: %v", ferr)
	}
}

func TestInstallWithOptionsEarlyPaths0681Blind(t *testing.T) {
	cfg := &config.Config{Sources: []config.SourceRef{{Name: "testsrc", URL: "http://127.0.0.1:1/index.json"}}}
	m := source.NewManager(cfg)
	cache := `{"sources":{"testsrc":{"updated_at":"2026-01-01T00:00:00Z","apps":{"nodl":{"name":"nodl","source":"testsrc","version":"1.0.0","download_url":""}}}}}`
	p := filepath.Join(t.TempDir(), "cache.json")
	if err := os.WriteFile(p, []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := m.LoadCache(p); n != 1 {
		t.Fatalf("LoadCache=%d", n)
	}
	pl := &Pipeline{Src: m}
	yes := true
	if err := pl.InstallWithOptions(context.Background(), "testsrc", "missing", InstallOptions{UserAccess: &yes}, nil); err == nil || !strings.Contains(err.Error(), "应用不存在") {
		t.Fatalf("未知应用应报应用不存在，实际 %v", err)
	}
	if err := pl.InstallWithOptions(context.Background(), "testsrc", "nodl", InstallOptions{UserAccess: &yes}, nil); err == nil || !strings.Contains(err.Error(), "下载链接") {
		t.Fatalf("无下载链接应报错，实际 %v", err)
	}
	if err := pl.InstallWithParams(context.Background(), "testsrc", "missing", nil, nil); err == nil || !strings.Contains(err.Error(), "应用不存在") {
		t.Fatalf("InstallWithParams 转发异常，实际 %v", err)
	}
	if err := pl.Install(context.Background(), "testsrc", "missing", nil); err == nil || !strings.Contains(err.Error(), "应用不存在") {
		t.Fatalf("Install 转发异常，实际 %v", err)
	}
}
