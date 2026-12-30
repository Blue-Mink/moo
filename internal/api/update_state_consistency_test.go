package api

// #46/#47（2026-12-24 用户实报）回归：
// 卡片显示「可更新」（HasUpdate/AvailableVersion 来自平台 upgradeInfo 或
// 规范卡合并），点更新却走社区源条目版本比较 → 409「没有可更新的更高版本」。
// 根因是展示目标与执行通道没有统一：平台目标必须走官方通道；源条目落后要提示
// 刷新源；无 sourceID 的平台目标不可执行，不能显示成社区卡更新。

import (
	"strings"
	"testing"

	"moo/internal/platform"
)

func TestApplyPlatformUpgrades_ManualCommunityNoSourceIDIgnored(t *testing.T) {
	byName := map[string]platform.InstalledApp{
		"mmh": {
			AppName: "mmh", Version: "0.2.08", Source: "thirdparty", ManualInstall: true,
			UpgradeInfo: &platform.UpgradeInfo{Version: "0.2.09"},
		},
	}
	out := []AppInfo{{
		Key: "mmh@testsrc", AppName: "mmh", Source: "testsrc",
		Installed: true, InstalledVersion: "0.2.08", LatestVersion: "0.2.08",
	}}
	applyPlatformUpgrades(out, byName)
	applyPlatformUpdateAuthority(out, byName)
	a := &out[0]
	if a.HasUpdate || a.AvailableVersion != "" {
		t.Fatalf("无 sourceID 的平台目标不能点官方通道，社区卡不应显示更新: %+v", *a)
	}
	if a.LatestVersion != "0.2.08" {
		t.Fatalf("LatestVersion 不应被不可执行的平台目标抬高: %q", a.LatestVersion)
	}
}

func TestApplyPlatformUpgrades_ManualCommunityWithSourceIDUsesPlatformTarget(t *testing.T) {
	byName := map[string]platform.InstalledApp{
		"mmh": {
			AppName: "mmh", Version: "0.2.08", Source: "thirdparty", ManualInstall: true,
			SourceID: "src-1", UpgradeInfo: &platform.UpgradeInfo{Version: "0.2.09"},
		},
	}
	out := []AppInfo{{
		Key: "mmh@testsrc", AppName: "mmh", Source: "testsrc",
		Installed: true, InstalledVersion: "0.2.08", LatestVersion: "0.2.08",
	}}
	applyPlatformUpgrades(out, byName)
	applyPlatformUpdateAuthority(out, byName)
	a := &out[0]
	if !a.HasUpdate || a.AvailableVersion != "0.2.09" || a.LatestVersion != "0.2.09" {
		t.Fatalf("带 sourceID 的平台目标应成为社区卡展示目标: %+v", *a)
	}
	plan := planInstalledUpdate(byName["mmh"], "0.2.08")
	if plan.route != updateRouteOfficial {
		t.Fatalf("展示平台目标时点击更新应走官方通道，实际 route=%v (%s)", plan.route, plan.reason)
	}
}

func TestApplyPlatformUpgrades_ManualCommunitySourceHigherWins(t *testing.T) {
	byName := map[string]platform.InstalledApp{
		"agent2api": {
			AppName: "agent2api", Version: "3.7.4", Source: "thirdparty", ManualInstall: true,
			SourceID:    "src-1",
			UpgradeInfo: &platform.UpgradeInfo{Version: "3.7.5", ChangeLog: "官方日志"},
		},
	}
	out := []AppInfo{{
		Key: "agent2api@shuangji66", AppName: "agent2api", Source: "shuangji66",
		Installed: true, InstalledVersion: "3.7.4", LatestVersion: "3.8.0",
		HasUpdate: true, AvailableVersion: "3.8.0",
	}}
	applyPlatformUpgrades(out, byName)
	applyPlatformUpdateAuthority(out, byName)
	a := &out[0]
	if !a.HasUpdate || a.AvailableVersion != "3.8.0" || a.LatestVersion != "3.8.0" {
		t.Fatalf("社区源自身更高目标应保留: %+v", *a)
	}
	if a.Changelog == "官方日志" || a.ReleaseNotes == "官方日志" {
		t.Fatalf("社区源目标胜出时不应混入官方 changeLog: %+v", *a)
	}
	plan := planInstalledUpdate(byName["agent2api"], "3.8.0")
	if plan.route != updateRouteCommunity {
		t.Fatalf("源目标更高时应走社区 FPK 通道，实际 route=%v (%s)", plan.route, plan.reason)
	}
}

func TestPlanInstalledUpdate_Cases(t *testing.T) {
	cases := []struct {
		name    string
		ia      platform.InstalledApp
		sourceV string
		want    updateRouteKind
		substr  string
	}{
		{
			name: "手动卡片平台目标且源条目落后 → 官方通道",
			ia: platform.InstalledApp{AppName: "mmh", Version: "0.2.08", Source: "thirdparty", SourceID: "src-1", ManualInstall: true,
				UpgradeInfo: &platform.UpgradeInfo{Version: "0.2.09"}},
			sourceV: "0.2.08", want: updateRouteOfficial,
		},
		{
			name: "appcenter 跟踪应用有平台目标 → 官方通道",
			ia: platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "official", SourceID: "388",
				UpgradeInfo: &platform.UpgradeInfo{Version: "1.2.0"}},
			sourceV: "1.1.0", want: updateRouteOfficial,
		},
		{
			name:    "appcenter 跟踪应用无平台目标 → 阻止并提示应用中心",
			ia:      platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "official", SourceID: "388"},
			sourceV: "1.5.0", want: updateRouteBlocked, substr: "应用中心",
		},
		{
			name:    "手动卡片源条目落后且无平台目标 → 提示刷新源",
			ia:      platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "thirdparty"},
			sourceV: "1.0.0", want: updateRouteBlocked, substr: "刷新应用源",
		},
		{
			name: "手动卡片平台目标缺 sourceID → 提示去应用中心",
			ia: platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "thirdparty",
				UpgradeInfo: &platform.UpgradeInfo{Version: "1.2.0"}},
			sourceV: "1.0.0", want: updateRouteBlocked, substr: "应用源 ID",
		},
		{
			name:    "手动卡片源条目更新 → 社区通道",
			ia:      platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "thirdparty"},
			sourceV: "1.1.0", want: updateRouteCommunity,
		},
		{
			name: "手动卡片平台目标更高且带 sourceID → 官方通道",
			ia: platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "thirdparty", SourceID: "src-1", ManualInstall: true,
				UpgradeInfo: &platform.UpgradeInfo{Version: "1.5.0"}},
			sourceV: "1.2.0", want: updateRouteOfficial,
		},
		{
			name: "手动卡片源目标更高 → 社区通道",
			ia: platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "thirdparty", SourceID: "src-1", ManualInstall: true,
				UpgradeInfo: &platform.UpgradeInfo{Version: "1.5.0"}},
			sourceV: "1.6.0", want: updateRouteCommunity,
		},
	}
	for _, c := range cases {
		plan := planInstalledUpdate(c.ia, c.sourceV)
		if plan.route != c.want {
			t.Errorf("%s: route=%v want %v (reason=%q)", c.name, plan.route, c.want, plan.reason)
			continue
		}
		if c.substr != "" && !strings.Contains(plan.reason, c.substr) {
			t.Errorf("%s: reason=%q 缺 %q", c.name, plan.reason, c.substr)
		}
	}
}

// 2026-12-30 门 2 M-1 回归：源目标 == 平台目标时，手动与自动都必须走社区通道；
// 只有平台目标严格高于源目标（或卡本身是官方源）才走官方通道。
func TestAutoUpdateTargetOfficial_MatchesManualPlan(t *testing.T) {
	iaEq := platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "thirdparty", SourceID: "src-1", ManualInstall: true,
		UpgradeInfo: &platform.UpgradeInfo{Version: "1.5.0"}}
	if autoUpdateTargetOfficial("testsrc", iaEq, "1.5.0", true) {
		t.Fatalf("源目标 == 平台目标时必须走社区通道（与 planInstalledUpdate 一致）")
	}
	if p := planInstalledUpdate(iaEq, "1.5.0"); p.route != updateRouteCommunity {
		t.Fatalf("手动判定应为社区通道，实际 %v (%s)", p.route, p.reason)
	}
	iaPlatHigher := platform.InstalledApp{AppName: "x", Version: "1.0.0", Source: "thirdparty", SourceID: "src-1", ManualInstall: true,
		UpgradeInfo: &platform.UpgradeInfo{Version: "1.5.0"}}
	if !autoUpdateTargetOfficial("testsrc", iaPlatHigher, "1.2.0", true) {
		t.Fatalf("平台目标严格更高时必须走官方通道")
	}
	if p := planInstalledUpdate(iaPlatHigher, "1.2.0"); p.route != updateRouteOfficial {
		t.Fatalf("手动判定应为官方通道，实际 %v (%s)", p.route, p.reason)
	}
	if autoUpdateTargetOfficial("testsrc", iaPlatHigher, "1.6.0", true) {
		t.Fatalf("源目标更高时必须走社区通道")
	}
	if !autoUpdateTargetOfficial(OfficialSourceID, iaEq, "1.5.0", false) {
		t.Fatalf("官方源卡片必须走官方通道")
	}
	if autoUpdateTargetOfficial("testsrc", iaEq, "1.5.0", false) {
		t.Fatalf("源条目缺失时不得仅凭平台目标反推官方通道")
	}
}

func TestApplyPlatformUpgrades_BlankPlatformVersionIgnored(t *testing.T) {
	byName := map[string]platform.InstalledApp{
		"x": {AppName: "x", Version: "1.0.0", Source: "official", SourceID: "1",
			UpgradeInfo: &platform.UpgradeInfo{Version: "   "}},
	}
	out := []AppInfo{{Key: "x@fnos-official", AppName: "x", Source: OfficialSourceID,
		Installed: true, InstalledVersion: "1.0.0", LatestVersion: "1.0.0"}}
	applyPlatformUpgrades(out, byName)
	if out[0].HasUpdate || out[0].AvailableVersion != "" {
		t.Fatalf("纯空白平台版本不应制造更新: %+v", out[0])
	}
}
