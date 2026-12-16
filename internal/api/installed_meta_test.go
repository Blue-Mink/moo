package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"moo/internal/attribution"
	"moo/internal/platform"
)

func withManifestRoots(t *testing.T, roots ...string) {
	t.Helper()
	old := manifestRoots
	manifestRoots = roots
	t.Cleanup(func() { manifestRoots = old })
}

func writeTestManifest(t *testing.T, root, app, body string) {
	t.Helper()
	dir := filepath.Join(root, app)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A：manifest 只落在 /var/apps 侧（@appcenter 只有载荷）时也必须读到。
func TestInstalledFactsVarAppsManifest(t *testing.T) {
	tmp := t.TempDir()
	varApps := filepath.Join(tmp, "var_apps")
	acct := filepath.Join(tmp, "appcenter")
	if err := os.MkdirAll(filepath.Join(acct, "new-api", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestManifest(t, varApps, "new-api",
		"appname = new-api\nversion = 1.0.0-rc.37\ndistributor = Blue-Mink\nmaintainer = QuantumNous\n")
	withManifestRoots(t, varApps, acct)
	f, ok := readManifestFacts("new-api")
	if !ok || f.Distributor != "Blue-Mink" || f.Maintainer != "QuantumNous" || f.Version != "1.0.0-rc.37" {
		t.Fatalf("facts=%+v ok=%v", f, ok)
	}
}

// A 反向：只有 @appcenter 目录、无 manifest → 读空（旧路径的行为，不得再当证据）。
func TestInstalledFactsAppcenterWithoutManifest(t *testing.T) {
	tmp := t.TempDir()
	acct := filepath.Join(tmp, "appcenter")
	if err := os.MkdirAll(filepath.Join(acct, "new-api", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	withManifestRoots(t, acct)
	if f, ok := readManifestFacts("new-api"); ok {
		t.Fatalf("unexpected facts %+v", f)
	}
}

// 生产默认候选根目录：/var/apps 优先于 /volN/@appcenter（manifest 的实际落盘处）。
func TestManifestRootsPreferVarApps(t *testing.T) {
	if len(manifestRoots) < 2 {
		t.Fatalf("roots=%v", manifestRoots)
	}
	if manifestRoots[0] != "/var/apps" {
		t.Fatalf("first root=%q want /var/apps", manifestRoots[0])
	}
	if !strings.HasPrefix(manifestRoots[1], "/vol1/@appcenter") {
		t.Fatalf("second root=%q want /vol1/@appcenter", manifestRoots[1])
	}
}

// B：持久化事实优先；版本与已装版本不一致时不采信（回退现读，此处为空）。
func TestInstalledFactsPrefersPersisted(t *testing.T) {
	tmp := t.TempDir()
	meta := attribution.NewInstalledMeta(tmp)
	meta.Put(attribution.InstalledFact{AppName: "new-api", Distributor: "Blue-Mink", Maintainer: "QuantumNous", Version: "1.0.0-rc.37"})
	withManifestRoots(t, filepath.Join(tmp, "empty"))
	f, ok := installedFactsFor(meta, "new-api", "1.0.0-rc.37")
	if !ok || f.Distributor != "Blue-Mink" {
		t.Fatalf("want persisted Blue-Mink, got %+v ok=%v", f, ok)
	}
	if _, ok := installedFactsFor(meta, "new-api", "1.0.0-52"); ok {
		t.Fatal("stale fact (version mismatch) must not be trusted")
	}
}

// 归属：manualInstall + 证据缺失（0.6.669 起：组内有非官方可装卡时官方卡
// 不再参与候选 → 已装代表落社区卡；no-evidence 只保留给「无非官方候选」）。
func TestCanonicalManualInstallNoEvidence(t *testing.T) {
	withDistributor(t, "")
	withManifestRoots(t, t.TempDir())
	off := tInstalled(tCard("new-api@fnos-official", OfficialSourceID, "new-api", "1.0.0-52"), "1.0.0-rc.37")
	src := tInstalled(tCard("new-api", "Blue-Mink", "new-api", "1.0.0-rc.52"), "1.0.0-rc.37")
	src.Distributor = "Blue-Mink"
	out := []AppInfo{off, src}
	ctx := &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"new-api": {AppName: "new-api", Version: "1.0.0-rc.37", Source: "thirdparty", ManualInstall: true},
	}}
	markInstalledCanonicalWith(out, nil, ctx)
	got := pickOf(out, "new-api")
	if got.Source != "Blue-Mink" {
		t.Fatalf("manualInstall + 有社区可装卡：want Blue-Mink, got %q/%q", got.Source, got.Attribution)
	}
}

// ---- 2026-12-14 补测（TASK A）：目录重建补齐事实的节流 + 持久化版本不符必须回退现读 ----

func setInstalledFactsRefreshAtForTest(t *testing.T, at time.Time) {
	t.Helper()
	installedFactsRefreshMu.Lock()
	old := installedFactsRefreshAt
	installedFactsRefreshAt = at
	installedFactsRefreshMu.Unlock()
	t.Cleanup(func() {
		installedFactsRefreshMu.Lock()
		installedFactsRefreshAt = old
		installedFactsRefreshMu.Unlock()
	})
}

// RV4 用例：目录重建时补齐已装事实（写入且可命中），且 10 分钟窗口内不重复读盘。
func TestRefreshInstalledFactsWritesAndThrottles(t *testing.T) {
	tmp := t.TempDir()
	varApps := filepath.Join(tmp, "var_apps")
	writeTestManifest(t, varApps, "new-api",
		"version = 1.0.0-rc.37\ndistributor = Blue-Mink\nmaintainer = QuantumNous\n")
	withManifestRoots(t, varApps)
	setInstalledFactsRefreshAtForTest(t, time.Time{})
	meta := attribution.NewInstalledMeta("")
	apps := map[string]platform.InstalledApp{"new-api": {AppName: "new-api", Version: "1.0.0-rc.37"}}

	refreshInstalledFacts(meta, apps)
	if f, ok := meta.Get("new-api"); !ok || f.Distributor != "Blue-Mink" || f.Version != "1.0.0-rc.37" {
		t.Fatalf("重建应写入已装事实：%+v ok=%v", f, ok)
	}

	// 清掉事实、换一个作者：窗口内再调不得重新读盘（事实应保持缺失）。
	meta.Forget("new-api")
	writeTestManifest(t, varApps, "new-api",
		"version = 1.0.0-rc.37\ndistributor = Second-Co\nmaintainer = SecondMo\n")
	refreshInstalledFacts(meta, apps)
	if f, ok := meta.Get("new-api"); ok {
		t.Fatalf("10 分钟内不应重复刷新，却写入了 %+v", f)
	}

	// 越过节流窗口后必须重新刷新（读到新作者）。
	setInstalledFactsRefreshAtForTest(t, time.Now().Add(-installedFactsRefreshInterval-time.Minute))
	refreshInstalledFacts(meta, apps)
	if f, ok := meta.Get("new-api"); !ok || f.Distributor != "Second-Co" {
		t.Fatalf("超过节流窗口应重新刷新：%+v ok=%v", f, ok)
	}
}

// RV7 用例：持久化版本与已装版本不一致 → 不采信旧事实，必须回退现读并回写。
func TestInstalledFactsVersionMismatchFallsBackRead(t *testing.T) {
	tmp := t.TempDir()
	varApps := filepath.Join(tmp, "var_apps")
	writeTestManifest(t, varApps, "new-api",
		"version = 1.0.0-rc.52\ndistributor = Fresh-Co\nmaintainer = FreshMo\n")
	withManifestRoots(t, varApps)
	meta := attribution.NewInstalledMeta(tmp)
	meta.Put(attribution.InstalledFact{AppName: "new-api", Distributor: "Stale-Co", Maintainer: "StaleMo", Version: "1.0.0-rc.37"})

	f, ok := installedFactsFor(meta, "new-api", "1.0.0-rc.52")
	if !ok || f.Distributor != "Fresh-Co" || !strings.Contains(f.Path, "var_apps") {
		t.Fatalf("版本不一致必须回退现读：facts=%+v ok=%v", f, ok)
	}
	if got, ok := meta.Get("new-api"); !ok || got.Distributor != "Fresh-Co" || got.Version != "1.0.0-rc.52" {
		t.Fatalf("现读结果应回写缓存：%+v ok=%v", got, ok)
	}
	if again, ok := installedFactsFor(meta, "new-api", "1.0.0-rc.52"); !ok || again.Distributor != "Fresh-Co" {
		t.Fatalf("回写后应命中缓存：%+v ok=%v", again, ok)
	}
}

// RV7 反向用另一半：版本一致时必须采信持久化事实（不得改为读盘）。
// 摘除 strictVersionEqual 判断后本用例会落到现读，拿到 Disk-Co → FAIL。
func TestInstalledFactsSameVersionTrustsPersisted(t *testing.T) {
	tmp := t.TempDir()
	varApps := filepath.Join(tmp, "var_apps")
	writeTestManifest(t, varApps, "new-api",
		"version = 1.0.0-rc.37\ndistributor = Disk-Co\nmaintainer = DiskMo\n")
	withManifestRoots(t, varApps)
	meta := attribution.NewInstalledMeta("")
	meta.Put(attribution.InstalledFact{AppName: "new-api", Distributor: "Persisted-Co", Maintainer: "PersistedMo", Version: "1.0.0-rc.37"})
	f, ok := installedFactsFor(meta, "new-api", "1.0.0-rc.37")
	if !ok || f.Distributor != "Persisted-Co" || f.Maintainer != "PersistedMo" {
		t.Fatalf("版本一致应采信持久化事实（不读盘）：%+v ok=%v", f, ok)
	}
}
