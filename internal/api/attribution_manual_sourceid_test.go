package api

import (
	"testing"

	"moo/internal/platform"
)

// yochacha 实证（2026-12-20）：Moo 从 moo-mate 源装 0.1.9，平台的 manualInstall
// 记录却带 sourceID=1854 且无 upgradeInfo。moo-mate 刷新到 1.0.0 后，源目录的
// 更新不能被 applyPlatformUpdateAuthority 压回已装 0.1.9。
func TestApplyPlatformUpdateAuthority_ManualInstallWithSourceIDPreservesSourceVersion(t *testing.T) {
	byName := map[string]platform.InstalledApp{
		"yochacha": {
			AppName: "yochacha", Version: "0.1.9", Source: "thirdparty",
			SourceID: "1854", ManualInstall: true,
		},
	}
	out := []AppInfo{{
		Key: "yochacha", AppName: "yochacha", Source: "moo-mate",
		Installed: true, InstalledVersion: "0.1.9",
		LatestVersion: "1.0.0", HasUpdate: true, AvailableVersion: "1.0.0",
	}}
	applyPlatformUpdateAuthority(out, byName)
	a := &out[0]
	if !a.HasUpdate || a.AvailableVersion != "1.0.0" || a.LatestVersion != "1.0.0" {
		t.Fatalf("manualInstall 第三方源更新应保留: HasUpdate=%v avail=%q latest=%q",
			a.HasUpdate, a.AvailableVersion, a.LatestVersion)
	}
}

func TestPlatformUpdateAuthorityTracked_ManualInstallRules(t *testing.T) {
	cases := []struct {
		name string
		ia   platform.InstalledApp
		want bool
	}{
		{"非 manual 的 thirdparty sourceID", platform.InstalledApp{Source: "thirdparty", SourceID: "98"}, true},
		{"manual thirdparty sourceID", platform.InstalledApp{Source: "thirdparty", SourceID: "1854", ManualInstall: true}, false},
		{"manual thirdparty 无 sourceID", platform.InstalledApp{Source: "thirdparty", ManualInstall: true}, false},
		{"manual official 仍跟踪", platform.InstalledApp{Source: "official", SourceID: "fnos-official", ManualInstall: true}, true},
	}
	for _, c := range cases {
		if got := platformUpdateAuthorityTracked(c.ia); got != c.want {
			t.Errorf("%s: platformUpdateAuthorityTracked=%v want %v", c.name, got, c.want)
		}
	}
}
