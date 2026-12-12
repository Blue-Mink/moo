package api

// 0.6.659（magpie 身份/内容串源修复）三处护栏：
//  1) applyOfficialDetail：面板 appDetail 的版本与目录版本不一致 ⇒ 一个字段
//     都不抄（面板对已装应用返回的是「已装包」记录，distributor/maintainer/
//     简介都是那个包的元数据）；
//  2) mergeOfficialCards：身份字段永不从同名社区卡借，描述只借同版本；
//  3) borrowOfficialPreviews：只借同版本预览图。

import (
	"fmt"
	"testing"

	"moo/internal/panel"
	"moo/internal/platform"
)

// offCard 构造官方目录卡。
func offCard(app, ver string) AppInfo {
	return AppInfo{
		Key: app + "@" + OfficialSourceID, AppName: app, DisplayName: app,
		Source: OfficialSourceID, LatestVersion: ver,
	}
}

// offDetail 构造面板 appDetail（含身份字段 + 安装大小）。
func offDetail(ver, desc, maint, dist string) panel.PanelDetail {
	return panel.PanelDetail{Version: ver, AppDetail: panel.PanelAppDetail{
		Desc:       desc,
		Maintainer: maint, MaintainerURL: "https://example.com/m",
		Distributor: dist, DistributorURL: "https://example.com/d",
		InstallSize: 1024,
	}}
}

// a) 版本不同 ⇒ 不抄任何字段（含描述/大小）
func TestOfficialIdentity0659_DetailVersionMismatchNoInherit(t *testing.T) {
	a := offCard("magpie", "0.1.4409")
	d := offDetail("1.1.30", "另一个包的简介", "yetone", "Blue-Mink")
	if applyOfficialDetail(&a, d) {
		t.Fatal("版本不符应返回 false（拒绝回填）")
	}
	if a.Description != "" || a.Maintainer != "" || a.MaintainerURL != "" ||
		a.Distributor != "" || a.DistributorURL != "" || a.SizeBytes != 0 {
		t.Fatalf("版本不符时不得抄任何字段：%+v", a)
	}
}

// b) 版本相同 ⇒ 正常回填
func TestOfficialIdentity0659_DetailVersionSameInherits(t *testing.T) {
	a := offCard("magpie", "1.1.30")
	d := offDetail("1.1.30", "官方简介", "yetone", "某发行者")
	if !applyOfficialDetail(&a, d) {
		t.Fatal("版本相同应允许回填")
	}
	if a.Description != "官方简介" || a.Maintainer != "yetone" ||
		a.Distributor != "某发行者" || a.SizeBytes != 1024 {
		t.Fatalf("同版本应回填全部展示字段：%+v", a)
	}
}

// b2) 任一方缺版本 ⇒ 无法比较，按旧口径放行（不误挡）
// 0.6.660 收紧：缺版本 = 不可信（面板 appName-only 查询会命中同名的已装包，
// 版本是唯一判别依据；宁可空也不写错身份）。
func TestOfficialIdentity0660_DetailMissingVersionRejected(t *testing.T) {
	a := offCard("magpie", "")
	d := offDetail("1.1.30", "简介", "yetone", "dist")
	if applyOfficialDetail(&a, d) {
		t.Fatal("缺版本时不应回填身份/简介")
	}
	if a.Description != "" || a.Maintainer != "" || a.Distributor != "" {
		t.Fatalf("缺版本时应保持原样：%+v", a)
	}
}

// 0.6.660：详情缓存按「应用名 + 版本」隔离，商店条目与已装包互不覆盖。
func TestOfficialIdentity0660_VersionScopedDetailCache(t *testing.T) {
	p := &Panel{detailCache: map[string]detailEntry{}}
	p.detailSet("magpie", "0.1.4409", offDetail("0.1.4409", "商店", "yetone", "慕云兮"))
	if d, ok := p.detailGet("magpie", "0.1.4409"); !ok || d.Version != "0.1.4409" {
		t.Fatalf("同版本应命中：%+v %v", d, ok)
	}
	if _, ok := p.detailGet("magpie", "1.1.30"); ok {
		t.Fatal("不同版本不应命中（防止已装包记录污染商店条目）")
	}
}

// c) 身份字段永不从同名社区卡借；同版本描述可借
func TestOfficialIdentity0659_MergeNeverBorrowsIdentity(t *testing.T) {
	comm := AppInfo{
		Key: "magpie@fnos-store", AppName: "magpie", DisplayName: "magpie",
		Source: "fnos-store", LatestVersion: "0.1.4409", Description: "同版本简介",
		Maintainer: "yetone", MaintainerURL: "https://example.com/yt",
		Distributor: "Blue-Mink", DistributorURL: "https://example.com/bm",
	}
	got := mergeOfficialCards([]AppInfo{comm}, []AppInfo{offCard("magpie", "0.1.4409")},
		map[string]platform.InstalledApp{})
	oc := got[len(got)-1]
	if oc.Source != OfficialSourceID {
		t.Fatalf("应追加官方卡：%+v", got)
	}
	if oc.Maintainer != "" || oc.MaintainerURL != "" || oc.Distributor != "" || oc.DistributorURL != "" {
		t.Fatalf("身份字段永不从同名社区卡借：%+v", oc)
	}
	if oc.Description != "同版本简介" {
		t.Fatalf("同版本描述可借：%+v", oc)
	}
}

// c2) 描述版本闸：异版本不借；多张同名社区卡时优先同版本那张
func TestOfficialIdentity0659_MergeDescVersionGate(t *testing.T) {
	old := AppInfo{
		Key: "magpie@src-old", AppName: "magpie", DisplayName: "magpie",
		Source: "src-old", LatestVersion: "1.1.30", Description: "旧版简介",
	}
	got := mergeOfficialCards([]AppInfo{old}, []AppInfo{offCard("magpie", "0.1.4409")},
		map[string]platform.InstalledApp{})
	if oc := got[len(got)-1]; oc.Description != "" {
		t.Fatalf("异版本描述不得借：%+v", oc)
	}
	same := AppInfo{
		Key: "magpie@src-same", AppName: "magpie", DisplayName: "magpie",
		Source: "src-same", LatestVersion: "0.1.4409", Description: "同版简介",
	}
	got2 := mergeOfficialCards([]AppInfo{old, same}, []AppInfo{offCard("magpie", "0.1.4409")},
		map[string]platform.InstalledApp{})
	if oc := got2[len(got2)-1]; oc.Description != "同版简介" {
		t.Fatalf("应优先借同版本描述：%+v", oc)
	}
}

// previewCard 构造带预览图的卡（n=0 表示无预览）。
func previewCard(key, app, display, src, ver string, n int) AppInfo {
	urls := make([]string, 0, n)
	for i := 0; i < n; i++ {
		urls = append(urls, fmt.Sprintf("https://example.com/%s-%d.png", app, i))
	}
	return AppInfo{
		Key: key, AppName: app, DisplayName: display, Source: src,
		LatestVersion: ver, PreviewCount: n, PreviewURLs: urls,
	}
}

// d) 预览图只借同版本；异版本一图不借
func TestOfficialIdentity0659_PreviewVersionGate(t *testing.T) {
	// 异版本：不借
	out := []AppInfo{
		previewCard("magpie@fnos-official", "magpie", "magpie", OfficialSourceID, "0.1.4409", 0),
		previewCard("magpie@src", "magpie", "magpie", "src", "1.1.30", 3),
	}
	borrowOfficialPreviews(out)
	if out[0].PreviewCount != 0 || len(out[0].PreviewURLs) != 0 {
		t.Fatalf("异版本预览图不得借：%+v", out[0])
	}
	// 同版本：借
	out2 := []AppInfo{
		previewCard("magpie@fnos-official", "magpie", "magpie", OfficialSourceID, "1.1.30", 0),
		previewCard("magpie@src", "magpie", "magpie", "src", "1.1.30", 2),
	}
	borrowOfficialPreviews(out2)
	if out2[0].PreviewCount != 2 || len(out2[0].PreviewURLs) != 2 {
		t.Fatalf("同版本预览图应借：%+v", out2[0])
	}
	// 归一名字回退（mag-pie vs magpie，显示名一致）仍要求同版本
	out3 := []AppInfo{
		previewCard("mag-pie@fnos-official", "mag-pie", "Magpie", OfficialSourceID, "1.1.30", 0),
		previewCard("magpie@src", "magpie", "Magpie", "src", "1.1.30", 1),
	}
	borrowOfficialPreviews(out3)
	if out3[0].PreviewCount != 1 {
		t.Fatalf("归一名字回退应在同版本时生效：%+v", out3[0])
	}
	out4 := []AppInfo{
		previewCard("mag-pie@fnos-official", "mag-pie", "Magpie", OfficialSourceID, "0.1.4409", 0),
		previewCard("magpie@src", "magpie", "Magpie", "src", "1.1.30", 1),
	}
	borrowOfficialPreviews(out4)
	if out4[0].PreviewCount != 0 {
		t.Fatalf("归一名字回退也不得跨版本借：%+v", out4[0])
	}
}
