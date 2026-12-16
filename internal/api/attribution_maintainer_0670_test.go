package api

import (
	"testing"

	"moo/internal/platform"
)

// 0.6.670：manifest 无 distributor 时用 maintainer 当作者证据。
// 实测：fnmedia-ext 装 1.4.21（manifest 仅 maintainer=yujian0815），源刷新到
// 1.4.22 后版本号对不上，旧逻辑 d=="" → 退回组内第一张卡（alexwcy123 1.4.19）。
func TestMaintainerFallbackPicksInstalledAuthorWhenSourceAhead(t *testing.T) {
	tmp := t.TempDir()
	writeTestManifest(t, tmp, "fnmedia-ext",
		"appname = fnmedia-ext\nversion = 1.4.21\nmaintainer = yujian0815\n")
	withManifestRoots(t, tmp)

	if got := installedManifestDistributor("fnmedia-ext", "1.4.21", nil); got != "yujian0815" {
		t.Fatalf("installedManifestDistributor = %q, want yujian0815", got)
	}

	y := tCard("fnmedia-ext@yujian0815", "yujian0815", "fnmedia-ext", "1.4.22")
	y.Maintainer = "yujian0815"
	out := []AppInfo{
		tInstalled(tCard("fnmedia-ext@alexwcy123", "alexwcy123", "fnmedia-ext", "1.4.19"), "1.4.21"),
		tInstalled(y, "1.4.21"),
	}
	ctx := &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"fnmedia-ext": {AppName: "fnmedia-ext", Version: "1.4.21", Source: "thirdparty"},
	}}
	markInstalledCanonicalWith(out, nil, ctx)
	got := pickOf(out, "fnmedia-ext")
	if got.Source != "yujian0815" || got.Attribution != "distributor" {
		t.Fatalf("want yujian0815/distributor, got %q/%q", got.Source, got.Attribution)
	}
	if out[0].Installed {
		t.Fatal("更旧版本的别家卡必须被降级")
	}
}

// distributor 存在时仍以 distributor 优先（不被 maintainer 抢走）。
func TestDistributorPreferredOverMaintainer(t *testing.T) {
	tmp := t.TempDir()
	writeTestManifest(t, tmp, "demo",
		"appname = demo\nversion = 1.0.0\ndistributor = Pub\nmaintainer = Orig\n")
	withManifestRoots(t, tmp)
	if got := installedManifestDistributor("demo", "1.0.0", nil); got != "Pub" {
		t.Fatalf("got %q, want Pub", got)
	}
}
