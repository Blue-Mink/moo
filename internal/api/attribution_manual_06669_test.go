package api

import (
	"testing"

	"moo/internal/platform"
)

func manualCtx(ia platform.InstalledApp) *canonicalPlatformCtx {
	return &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{"new-api": ia}}
}

// manualFixture：官方目录条目与社区条目同名、同 distributor（2026-12-14
// new-api 实锤：官方目录本身写 distributor=Blue-Mink），制造平票。
func manualFixture(officialLatest, communityLatest string) []AppInfo {
	off := tCard("new-api@fnos-official", OfficialSourceID, "new-api", officialLatest)
	off.Distributor = "Blue-Mink"
	comm := tCard("new-api@Blue-Mink", "Blue-Mink", "new-api", communityLatest)
	comm.Distributor = "Blue-Mink"
	return []AppInfo{tInstalled(off, "1.0.0-52"), tInstalled(comm, "1.0.0-52")}
}

func manualIA(extra platform.InstalledApp) platform.InstalledApp {
	extra.AppName = "new-api"
	extra.Version = "1.0.0-52"
	extra.Source = "thirdparty"
	extra.ManualInstall = true
	return extra
}

// 平台声明 manualInstall（未登记来源）时，官方卡不得凭版本命中/作者平票
// 独占已装代表——三种历史上全落官方的形态都必须落到社区卡。
func TestManualInstallExcludesOfficialCanonical(t *testing.T) {
	withDistributor(t, "Blue-Mink")
	cases := []struct{ name, off, com string }{
		{"官方领先 rc.52 / 社区 rc.37", "1.0.0-rc.52", "1.0.0-rc.37"},
		{"官方与社区同 rc.52", "1.0.0-rc.52", "1.0.0-rc.52"},
		{"官方与社区同 1.0.0-52（=已装）", "1.0.0-52", "1.0.0-52"},
	}
	for _, c := range cases {
		out := manualFixture(c.off, c.com)
		markInstalledCanonicalWith(out, nil, manualCtx(manualIA(platform.InstalledApp{})))
		got := pickOf(out, "new-api")
		if got.Source != "Blue-Mink" {
			t.Fatalf("%s: want Blue-Mink, got source=%q attribution=%q", c.name, got.Source, got.Attribution)
		}
		if got.InstalledVersion != "1.0.0-52" {
			t.Fatalf("%s: installed_version=%q", c.name, got.InstalledVersion)
		}
		for _, a := range out {
			if a.Source == OfficialSourceID && a.Installed {
				t.Fatalf("%s: official card still installed", c.name)
			}
		}
	}
}

// 反向半边：平台登记了来源（SourceID 非空）→ 官方卡必须保持，不能因
// manualInstall 标记误翻（真实官方安装不受本修复影响）。
func TestManualInstallKeepsTrackedOfficial(t *testing.T) {
	withDistributor(t, "Blue-Mink")
	out := manualFixture("1.0.0-52", "1.0.0-52")
	ia := manualIA(platform.InstalledApp{Source: "official", SourceID: "fnos-official"})
	markInstalledCanonicalWith(out, nil, manualCtx(ia))
	got := pickOf(out, "new-api")
	if got.Source != OfficialSourceID || got.Attribution != "platform" {
		t.Fatalf("want official/platform, got %q/%q", got.Source, got.Attribution)
	}
}

// 反向半边：非 manualInstall（平台未声明手动）→ 维持旧行为，不借此翻卡。
func TestNonManualInstallDoesNotExcludeOfficial(t *testing.T) {
	withDistributor(t, "Blue-Mink")
	out := manualFixture("1.0.0-rc.52", "1.0.0-rc.37")
	ia := manualIA(platform.InstalledApp{})
	ia.ManualInstall = false
	markInstalledCanonicalWith(out, nil, manualCtx(ia))
	got := pickOf(out, "new-api")
	if got.Source != OfficialSourceID {
		t.Fatalf("非 manual 应维持旧行为（官方卡保持），got %q/%q", got.Source, got.Attribution)
	}
}
