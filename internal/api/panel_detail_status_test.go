package api

// 0.6.671（new-api 官方卡串源）四条护栏：
//  1) applyOfficialDetail 要求面板 detail.Status 为目录条目（noinstall/空）——
//     已装包记录（running 等）的身份/简介一律不抄；
//  2) detailGet 对已装包记录只宽限 detailInstalledGrace，超时丢弃重取；
//  3) detailSet 不允许已装包记录覆盖已取到的目录条目；
//  4) InvalidateDetails 按应用前缀清缓存（finalizeOp 安装/更新/卸载终态调用）。

import (
	"testing"
	"time"
)

// 已装包记录（status=running）即使版本与目录一致，也不得回填任何字段。
func TestOfficialIdentity0671_InstalledDetailRejected(t *testing.T) {
	a := offCard("new-api", "1.0.0-52")
	d := offDetail("1.0.0-52", "社区包简介", "QuantumNous", "Blue-Mink")
	d.Status = "running"
	if applyOfficialDetail(&a, d) {
		t.Fatal("已装包记录不得回填官方卡")
	}
	if a.Description != "" || a.Maintainer != "" || a.Distributor != "" ||
		a.DistributorURL != "" || a.SizeBytes != 0 {
		t.Fatalf("status=running 时不得抄任何字段：%+v", a)
	}
}

// 目录条目（status=noinstall）正常回填；空 status 向后兼容。
func TestOfficialIdentity0671_CatalogDetailApplied(t *testing.T) {
	for _, st := range []string{"noinstall", ""} {
		a := offCard("new-api", "1.0.0-52")
		d := offDetail("1.0.0-52", "官方简介", "BooNous", "BooNous")
		d.Status = st
		if !applyOfficialDetail(&a, d) {
			t.Fatalf("status=%q 应允许回填", st)
		}
		if a.Distributor != "BooNous" || a.Description != "官方简介" {
			t.Fatalf("status=%q 应回填官方身份：%+v", st, a)
		}
	}
}

// 已装包记录超过宽限期 ⇒ 当 miss 并删除（下一轮重取）。
func TestOfficialIdentity0671_DetailGetDropsStaleInstalled(t *testing.T) {
	p := &Panel{detailCache: map[string]detailEntry{}}
	d := offDetail("1.0.0-52", "社区包简介", "QuantumNous", "Blue-Mink")
	d.Status = "running"
	p.detailCache[panelDetailKey("new-api", "1.0.0-52")] = detailEntry{
		detail: d, ok: true, at: time.Now().Add(-detailInstalledGrace - time.Minute),
	}
	if _, ok := p.detailGet("new-api", "1.0.0-52"); ok {
		t.Fatal("超宽限期的已装包记录应视为 miss")
	}
	if _, ok := p.detailCache[panelDetailKey("new-api", "1.0.0-52")]; ok {
		t.Fatal("视为 miss 时应删除条目，避免再次命中")
	}
}

// 宽限期内可命中（不刷屏重取），但 applyOfficialDetail 仍会拒绝使用。
func TestOfficialIdentity0671_DetailGetServesInstalledWithinGrace(t *testing.T) {
	p := &Panel{detailCache: map[string]detailEntry{}}
	d := offDetail("1.0.0-52", "社区包简介", "QuantumNous", "Blue-Mink")
	d.Status = "running"
	p.detailCache[panelDetailKey("new-api", "1.0.0-52")] = detailEntry{
		detail: d, ok: true, at: time.Now().Add(-time.Minute),
	}
	got, ok := p.detailGet("new-api", "1.0.0-52")
	if !ok || got.Status != "running" {
		t.Fatalf("宽限期内应命中：ok=%v %+v", ok, got)
	}
	a := offCard("new-api", "1.0.0-52")
	if applyOfficialDetail(&a, got) || a.Distributor != "" {
		t.Fatal("宽限期命中的已装包记录仍不得回填")
	}
}

// 已取到的目录条目不得被随后的已装包记录覆盖。
func TestOfficialIdentity0671_DetailSetKeepsCatalogEntry(t *testing.T) {
	p := &Panel{detailCache: map[string]detailEntry{}}
	good := offDetail("1.0.0-52", "官方简介", "BooNous", "BooNous")
	good.Status = "noinstall"
	p.detailSet("new-api", "1.0.0-52", good)
	bad := offDetail("1.0.0-52", "社区包简介", "QuantumNous", "Blue-Mink")
	bad.Status = "running"
	p.detailSet("new-api", "1.0.0-52", bad)
	got, ok := p.detailGet("new-api", "1.0.0-52")
	if !ok || got.AppDetail.Distributor != "BooNous" || got.Status != "noinstall" {
		t.Fatalf("目录条目被已装包记录覆盖了：ok=%v %+v", ok, got)
	}
}

// InvalidateDetails 只清目标应用（前缀 app@ 精确匹配，不误伤 new-api2）。
func TestOfficialIdentity0671_InvalidateDetailsScoped(t *testing.T) {
	p := &Panel{detailCache: map[string]detailEntry{}}
	for _, n := range []string{"new-api", "new-api", "new-api2", "other"} {
		d := offDetail("1.0.0-52", "简介", "m", "d")
		d.Status = "noinstall"
		p.detailSet(n, "1.0.0-52", d)
	}
	p.InvalidateDetails("new-api")
	if _, ok := p.detailGet("new-api", "1.0.0-52"); ok {
		t.Fatal("new-api 详情应被清除")
	}
	if _, ok := p.detailGet("new-api2", "1.0.0-52"); !ok {
		t.Fatal("new-api2 不应被前缀误伤")
	}
	if _, ok := p.detailGet("other", "1.0.0-52"); !ok {
		t.Fatal("其它应用不应被清除")
	}
	p.InvalidateDetails("")
	if _, ok := p.detailGet("other", "1.0.0-52"); !ok {
		t.Fatal("空应用名应为 no-op")
	}
}
