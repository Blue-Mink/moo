package api

import (
	"testing"

	"moo/internal/attribution"
)

func withDistributor(t *testing.T, d string) {
	t.Helper()
	old := manifestDistributorFor
	manifestDistributorFor = func(string, string, *attribution.InstalledMeta) string { return d }
	t.Cleanup(func() { manifestDistributorFor = old })
}

// 源已领先已装版本：distributor 唯一同作者且不早于已装 → 翻到真实源卡。
func TestCanonicalDistributorWhenSourceAhead(t *testing.T) {
	withDistributor(t, "Pub")
	hub := tCard("magpie@Pub", "Pub", "magpie", "1.1.31")
	hub.Distributor = "Pub"
	out := []AppInfo{
		tInstalled(tCard("magpie@fnos-official", OfficialSourceID, "magpie", "0.1.4409"), "1.1.30"),
		tInstalled(hub, "1.1.30"),
		tInstalled(tCard("magpie@misc", "misc", "magpie", "0.1.6068"), "1.1.30"),
	}
	markInstalledCanonicalWith(out, nil, tCtx(""))
	got := pickOf(out, "magpie")
	if got.Source != "Pub" || got.Attribution != "distributor" {
		t.Fatalf("want Pub/distributor, got %q/%q", got.Source, got.Attribution)
	}
}

// 同作者多卡 → 不翻。
func TestCanonicalDistributorAheadAmbiguous(t *testing.T) {
	withDistributor(t, "Pub")
	a := tCard("magpie@Pub", "Pub", "magpie", "1.1.31")
	a.Distributor = "Pub"
	b := tCard("magpie@Pub2", "Pub2", "magpie", "1.2.0")
	b.Distributor = "Pub"
	out := []AppInfo{
		tInstalled(tCard("magpie@fnos-official", OfficialSourceID, "magpie", "0.1.4409"), "1.1.30"),
		tInstalled(a, "1.1.30"),
		tInstalled(b, "1.1.30"),
	}
	markInstalledCanonicalWith(out, nil, tCtx(""))
	if got := pickOf(out, "magpie"); got.Source != OfficialSourceID || got.Attribution != "ambiguous" {
		t.Fatalf("want official/ambiguous, got %q/%q", got.Source, got.Attribution)
	}
}

// 同作者但版本落后（降级）→ 不翻。
func TestCanonicalDistributorAheadNoDowngrade(t *testing.T) {
	withDistributor(t, "Pub")
	old := tCard("magpie@Pub", "Pub", "magpie", "1.0.0")
	old.Distributor = "Pub"
	out := []AppInfo{
		tInstalled(tCard("magpie@fnos-official", OfficialSourceID, "magpie", "0.1.4409"), "1.1.30"),
		tInstalled(old, "1.1.30"),
	}
	markInstalledCanonicalWith(out, nil, tCtx(""))
	if got := pickOf(out, "magpie"); got.Source != OfficialSourceID {
		t.Fatalf("降级卡不应被选中: %q", got.Source)
	}
}
