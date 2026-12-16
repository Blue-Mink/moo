package api

// 2026-12-15 归属批次反向验证补测（RV4 / RV7）。
// RV4：目录重建必须调用 refreshInstalledFacts —— 持久化事实版本陈旧时按 manifest 重读回写。
// RV7：持久化事实的版本闸门必须是「双方可解析且相等」（strictVersionEqual）；
//      不可解析版本串即使字面相同也不得采信（换装后必须重新读盘）。

import (
	"path/filepath"
	"testing"
	"time"

	"moo/internal/attribution"
	"moo/internal/platform"
)

// RV4 补测：目录重建时持久化事实版本 != 平台报的已装版本 → 必须按 manifest 刷新。
// 摘除 store_catalog.go 的 refreshInstalledFacts(...) 调用后，本用例首断言即 FAIL。
func TestRV4CatalogRebuildRefreshesStaleFact(t *testing.T) {
	s := installedFactsCatalogServer(t) // 假 daemon 报 new-api 1.0.0-rc.37
	varApps := filepath.Join(t.TempDir(), "var_apps")
	writeTestManifest(t, varApps, "new-api",
		"version = 1.0.0-rc.37\ndistributor = Blue-Mink\nmaintainer = QuantumNous\n")
	withManifestRoots(t, varApps)
	setInstalledFactsRefreshAtForTest(t, time.Time{})
	s.InstalledMeta.Put(attribution.InstalledFact{
		AppName: "new-api", Distributor: "Stale-Co", Maintainer: "StaleMo", Version: "1.0.0-rc.20",
	})

	if out := s.buildCatalog("rv4-stale"); len(out) != 1 {
		t.Fatalf("目录条目数=%d want 1", len(out))
	}
	f, ok := s.InstalledMeta.Get("new-api")
	if !ok || f.Distributor != "Blue-Mink" || f.Version != "1.0.0-rc.37" {
		t.Fatalf("目录重建应按 manifest 刷新陈旧事实：%+v ok=%v", f, ok)
	}
}

// RV3 补测（2026-12-15）：manualInstall 且组内无非官方「本机可装」卡 →
// 官方卡保持代表，但必须显式标注 Attribution=no-evidence（不再静默回退）。
// 摘除 store_catalog.go 的 no-evidence 块后 Attribution 为空 → FAIL。
func TestRV3ManualInstallNoEvidenceWhenNoCommunityCandidate(t *testing.T) {
	withDistributor(t, "")
	withManifestRoots(t, t.TempDir())
	off := tInstalled(tCard("new-api@fnos-official", OfficialSourceID, "new-api", "1.0.0-52"), "1.0.0-rc.37")
	src := tCard("new-api", "Blue-Mink", "new-api", "1.0.0-rc.52")
	src.Archs = []string{"no-such-arch"} // 本机架构不可装 → 不能当候选
	out := []AppInfo{off, tInstalled(src, "1.0.0-rc.37")}
	ctx := &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"new-api": {AppName: "new-api", Version: "1.0.0-rc.37", Source: "thirdparty", ManualInstall: true},
	}}
	markInstalledCanonicalWith(out, nil, ctx)
	got := pickOf(out, "new-api")
	if got.Source != OfficialSourceID || got.Attribution != "no-evidence" {
		t.Fatalf("want official/no-evidence, got %q/%q", got.Source, got.Attribution)
	}
}

// RV7 补测：版本串不可解析时（local-build），字面相等也不算「同版本」，
// 必须回退现读并回写。摘掉 strictVersionEqual 闸门（字面比较/无条件采信）后本用例 FAIL。
func TestRV7UnparsableVersionFactNotTrusted(t *testing.T) {
	tmp := t.TempDir()
	varApps := filepath.Join(tmp, "var_apps")
	writeTestManifest(t, varApps, "new-api",
		"version = local-build\ndistributor = Disk-Co\nmaintainer = DiskMo\n")
	withManifestRoots(t, varApps)
	meta := attribution.NewInstalledMeta(tmp)
	meta.Put(attribution.InstalledFact{
		AppName: "new-api", Distributor: "Persisted-Co", Maintainer: "PersistedMo", Version: "local-build",
	})

	f, ok := installedFactsFor(meta, "new-api", "local-build")
	if !ok || f.Distributor != "Disk-Co" {
		t.Fatalf("不可解析版本不得作为换装判等依据，必须回退现读：facts=%+v ok=%v", f, ok)
	}
	if got, ok := meta.Get("new-api"); !ok || got.Distributor != "Disk-Co" {
		t.Fatalf("现读结果应回写缓存：%+v ok=%v", got, ok)
	}
}
