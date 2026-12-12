package api

import (
	"testing"

	"moo/internal/attribution"
	"moo/internal/platform"
)

func TestStrictVersionEqual(t *testing.T) {
	if !strictVersionEqual("v1.1.30", "1.1.30") {
		t.Fatal("v 前缀应判等")
	}
	if strictVersionEqual("latest-1.1.30", "1.1.30") || strictVersionEqual("", "1.1.30") {
		t.Fatal("不可比/空串不得判等")
	}
}

func TestFillListInstallConflicts(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("x@A", "A", "x", "1.0.0"), "1.0.0"),
		tCard("x@A2", "A", "x", "1.0.0"), // 同源同版本
		tCard("x@B", "B", "x", "2.0.0"),  // 不同源
	}
	out[1].LatestVersion = "1.0.0"
	fillListInstallConflicts(out)
	if out[1].InstallConflict != "same" {
		t.Fatalf("want same, got %q", out[1].InstallConflict)
	}
	if out[2].InstallConflict != "different" {
		t.Fatalf("want different, got %q", out[2].InstallConflict)
	}
}

// 平台登记 → 官方卡优先。
func TestCanonicalTrackedKeepsOfficial(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("git@fnos-official", OfficialSourceID, "git", "2.56.1"), "2.56.1"),
		tInstalled(tCard("git@shuangji66", "shuangji66", "git", "2.56.1"), "2.56.1"),
	}
	markInstalledCanonicalWith(out, nil, &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"git": {AppName: "git", Version: "2.56.1", Source: "thirdparty", SourceID: "49"},
	}})
	if got := pickOf(out, "git"); got.Source != OfficialSourceID || got.Attribution != "platform" {
		t.Fatalf("want official/platform, got %q/%q", got.Source, got.Attribution)
	}
}

// 同版本多卡无法裁决 → 不翻。
func TestCanonicalAmbiguousKeepsStatusQuo(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("x@fnos-official", OfficialSourceID, "x", "9.9.9"), "1.0.0"),
		tInstalled(tCard("x@A", "A", "x", "1.0.0"), "1.0.0"),
		tInstalled(tCard("x@B", "B", "x", "1.0.0"), "1.0.0"),
	}
	markInstalledCanonicalWith(out, nil, &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"x": {AppName: "x", Version: "1.0.0", Source: "thirdparty"},
	}})
	if got := pickOf(out, "x"); got.Source != OfficialSourceID || got.Attribution != "ambiguous" {
		t.Fatalf("want official/ambiguous, got %q/%q", got.Source, got.Attribution)
	}
}

// 账本优先于版本平票。
func TestCanonicalLedgerWinsTie(t *testing.T) {
	led := attribution.New("")
	led.Record(attribution.Entry{AppName: "x", Source: "B", Version: "1.0.0"})
	out := []AppInfo{
		tInstalled(tCard("x@fnos-official", OfficialSourceID, "x", "9.9.9"), "1.0.0"),
		tInstalled(tCard("x@A", "A", "x", "1.0.0"), "1.0.0"),
		tInstalled(tCard("x@B", "B", "x", "1.0.0"), "1.0.0"),
	}
	markInstalledCanonicalWith(out, nil, &canonicalPlatformCtx{
		installed: map[string]platform.InstalledApp{"x": {AppName: "x", Version: "1.0.0", Source: "thirdparty"}},
		ledger:    led,
	})
	if got := pickOf(out, "x"); got.Source != "B" || got.Attribution != "ledger" {
		t.Fatalf("want B/ledger, got %q/%q", got.Source, got.Attribution)
	}
}

// 不可比版本不判等
func TestCanonicalUnparsableVersionNoFlip(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("x@fnos-official", OfficialSourceID, "x", "9.9.9"), "1.0.0"),
		tInstalled(tCard("x@A", "A", "x", "latest-1.0.0"), "1.0.0"),
	}
	markInstalledCanonicalWith(out, nil, &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"x": {AppName: "x", Version: "1.0.0", Source: "thirdparty"},
	}})
	if got := pickOf(out, "x"); got.Source != OfficialSourceID || got.Attribution != "" {
		t.Fatalf("不可比版本不应翻: %q/%q", got.Source, got.Attribution)
	}
}

// 架构不可装不参与归属。
func TestCanonicalArchMismatchNoFlip(t *testing.T) {
	arm := tCard("x@A", "A", "x", "1.0.0")
	arm.Archs = []string{"arm"}
	out := []AppInfo{
		tInstalled(tCard("x@fnos-official", OfficialSourceID, "x", "9.9.9"), "1.0.0"),
		tInstalled(arm, "1.0.0"),
	}
	markInstalledCanonicalWith(out, nil, &canonicalPlatformCtx{installed: map[string]platform.InstalledApp{
		"x": {AppName: "x", Version: "1.0.0", Source: "thirdparty"},
	}})
	if got := pickOf(out, "x"); got.Source != OfficialSourceID {
		t.Fatalf("架构不符不应翻: %q", got.Source)
	}
}

// 0.6.654：列表冲突提示必须覆盖「大小写同名变体」——0.6.653 只按字面
// appname 分组，Magpie(bekafka)/magpie 这种变体卡点安装会绕过确认框。
func TestFillListInstallConflictsCaseVariant(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("magpie@Blue-Mink", "Blue-Mink", "magpie", "1.1.30"), "1.1.30"),
		tCard("Magpie", "bekafka", "Magpie", "0.1.6068"),
		tCard("magpie@fnos-official", OfficialSourceID, "magpie", "0.1.4409"),
	}
	fillListInstallConflicts(out)
	if out[1].InstallConflict != "different" {
		t.Fatalf("大小写变体应提示 different，实际 %q", out[1].InstallConflict)
	}
	if out[2].InstallConflict != "different" {
		t.Fatalf("字面同名非同源应提示 different，实际 %q", out[2].InstallConflict)
	}
	if out[0].InstallConflict != "" {
		t.Fatalf("已装卡不填冲突，实际 %q", out[0].InstallConflict)
	}
}

// 变体卡同源同版本 → same（不是 different）。
func TestFillListInstallConflictsCaseVariantSame(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("x@A", "A", "x", "1.0.0"), "1.0.0"),
		tCard("X@A2", "A", "X", "1.0.0"),
	}
	fillListInstallConflicts(out)
	if out[1].InstallConflict != "same" {
		t.Fatalf("同源同版本变体应提示 same，实际 %q", out[1].InstallConflict)
	}
}

// 空 appname 不参与分组；只有一张卡不产生冲突。
func TestFillListInstallConflictsIgnoresEmptyAndSingle(t *testing.T) {
	out := []AppInfo{
		tInstalled(tCard("k1", "A", "", "1.0.0"), "1.0.0"),
		tCard("k2", "B", "", "2.0.0"),
		tCard("k3", "C", "solo", "1.0.0"),
	}
	fillListInstallConflicts(out)
	for i := range out {
		if out[i].InstallConflict != "" {
			t.Fatalf("out[%d] 不应有冲突，实际 %q", i, out[i].InstallConflict)
		}
	}
}

// 详情路径：变体组也要参与 install_conflict（union）。
func TestInstallConflictOfCaseVariantPeer(t *testing.T) {
	self := tCard("Magpie", "bekafka", "Magpie", "0.1.6068")
	g := unionSameNameGroups([]SameNameEntry{
		{Key: "Magpie", Source: "bekafka", Version: "0.1.6068"},
	}, []SameNameEntry{
		{Key: "magpie@Blue-Mink", Source: "Blue-Mink", Version: "1.1.30", Installed: true},
	})
	if got := installConflictOf(&self, g); got != "different" {
		t.Fatalf("变体已装卡应判 different，实际 %q", got)
	}
	off := tCard("1Panel", OfficialSourceID, "1Panel", "1.0.12")
	g2 := unionSameNameGroups([]SameNameEntry{
		{Key: "1Panel", Source: OfficialSourceID, Version: "1.0.12"},
	}, []SameNameEntry{
		{Key: "1panel@ZJB518", Source: "ZJB518", Version: "2.0.14", Installed: true},
	})
	if got := installConflictOf(&off, g2); got != "different" {
		t.Fatalf("官方变体卡应判 different，实际 %q", got)
	}
	offInstalled := tCard("Git@LI1223081906", "LI1223081906", "Git", "2.55.0")
	g3 := unionSameNameGroups([]SameNameEntry{
		{Key: "Git@LI1223081906", Source: "LI1223081906", Version: "2.55.0"},
	}, []SameNameEntry{
		{Key: "git@fnos-official", Source: OfficialSourceID, Version: "2.56.1", Installed: true},
	})
	if got := installConflictOf(&offInstalled, g3); got != "official" {
		t.Fatalf("已装卡为官方时应判 official，实际 %q", got)
	}
}

// union 保持顺序与 nil 语义。
func TestUnionSameNameGroups(t *testing.T) {
	a := []SameNameEntry{{Key: "a"}}
	if got := unionSameNameGroups(a, nil); len(got) != 1 || got[0].Key != "a" {
		t.Fatalf("ci 为空应原样返回，实际 %+v", got)
	}
	b := []SameNameEntry{{Key: "b"}}
	got := unionSameNameGroups(a, b)
	if len(got) != 2 || got[0].Key != "a" || got[1].Key != "b" {
		t.Fatalf("union 顺序错: %+v", got)
	}
	if len(a) != 1 {
		t.Fatalf("不得改写入参，实际 %+v", a)
	}
}

// 详情 handler 口径：union 后判定；ci 为空退化旧行为。
func TestApplyDetailInstallConflict(t *testing.T) {
	self := tCard("Magpie", "bekafka", "Magpie", "0.1.6068")
	entries := []SameNameEntry{{Key: "Magpie", Source: "bekafka", Version: "0.1.6068"}}
	ci := []SameNameEntry{{Key: "magpie@Blue-Mink", Source: "Blue-Mink", Version: "1.1.30", Installed: true}}
	applyDetailInstallConflict(&self, entries, ci)
	if self.InstallConflict != "different" {
		t.Fatalf("详情应带变体冲突提示，实际 %q", self.InstallConflict)
	}
	self2 := tCard("solo", "A", "solo", "1.0.0")
	applyDetailInstallConflict(&self2, []SameNameEntry{{Key: "solo", Source: "A", Version: "1.0.0"}}, nil)
	if self2.InstallConflict != "" {
		t.Fatalf("无同组卡不应有冲突，实际 %q", self2.InstallConflict)
	}
	self3 := tCard("x@A", "A", "x", "1.0.0")
	applyDetailInstallConflict(&self3, []SameNameEntry{
		{Key: "x@A", Source: "A", Version: "1.0.0"},
		{Key: "x@B", Source: "B", Version: "2.0.0", Installed: true},
	}, nil)
	if self3.InstallConflict != "different" {
		t.Fatalf("字面同名组旧行为应保留，实际 %q", self3.InstallConflict)
	}
}
