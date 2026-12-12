package api

import (
	"testing"

	"moo/internal/platform"
)

func tCard(key, src, app, ver string) AppInfo {
	return AppInfo{Key: key, AppName: app, Source: src, LatestVersion: ver}
}

func tInstalled(a AppInfo, ver string) AppInfo {
	a.Installed = true
	a.InstalledVersion = ver
	return a
}

func tCtx(sourceID string) *canonicalPlatformCtx {
	return &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"magpie": {AppName: "magpie", Version: "1.1.30", Source: "thirdparty", SourceID: sourceID},
	}}
}

func pickOf(out []AppInfo, name string) AppInfo {
	for _, a := range out {
		if a.Installed && a.AppName == name {
			return a
		}
	}
	return AppInfo{}
}

// magpie 夹具：untracked → 翻到版本匹配的社区卡。
func TestCanonicalUntrackedFlipsToVersionMatch(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("magpie@fnos-official", OfficialSourceID, "magpie", "0.1.4409"), "1.1.30"),
		tInstalled(tCard("magpie@Blue-Mink", "Blue-Mink", "magpie", "1.1.30"), "1.1.30"),
		tInstalled(tCard("magpie@bekafka", "bekafka", "magpie", "0.1.6068"), "1.1.30"),
	}
	markInstalledCanonicalWith(out, nil, tCtx(""))
	got := pickOf(out, "magpie")
	if got.Source != "Blue-Mink" || got.Attribution != "version" {
		t.Fatalf("want Blue-Mink/version, got %q/%q", got.Source, got.Attribution)
	}
	if out[0].Installed || out[2].Installed {
		t.Fatal("非规范卡必须降级")
	}
}
