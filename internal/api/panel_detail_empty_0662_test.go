package api

import (
	"testing"
	"time"

	"moo/internal/panel"
)

// 0.6.662：ok=true 但字段全空的详情条目必须当 miss，否则吃满 24h TTL
// 导致卡面简介/发行者长期空白且不重拉（real-time-bus / tongchuan 实测）。
func TestDetailEmptyTreatedAsMiss_0662(t *testing.T) {
	p := &Panel{detailCache: map[string]detailEntry{}}
	now := time.Now()
	p.detailCache[panelDetailKey("real-time-bus", "1.0.0")] = detailEntry{
		detail: panel.PanelDetail{AppName: "real-time-bus", Version: "1.0.0"},
		ok:     true,
		at:     now,
	}
	if d, ok := p.detailGet("real-time-bus", "1.0.0"); ok {
		t.Fatalf("空字段条目应视为 miss，实际命中: %+v", d)
	}
	if detailHasContent(p.detailCache[panelDetailKey("real-time-bus", "1.0.0")].detail) {
		t.Fatal("detailHasContent 对空字段条目应返回 false")
	}
}

// 有内容的条目仍正常命中（回归护栏，避免把正常缓存也判 miss）。
func TestDetailContentStillHit_0662(t *testing.T) {
	p := &Panel{detailCache: map[string]detailEntry{}}
	p.detailCache[panelDetailKey("magpie", "0.1.4409")] = detailEntry{
		detail: panel.PanelDetail{
			AppName: "magpie", Version: "0.1.4409",
			AppDetail: panel.PanelAppDetail{Distributor: "慕云兮", Desc: "开源的本地模型网关（MIT）"},
		},
		ok: true,
		at: time.Now(),
	}
	d, ok := p.detailGet("magpie", "0.1.4409")
	if !ok || d.AppDetail.Distributor != "慕云兮" {
		t.Fatalf("有内容条目应命中: ok=%v d=%+v", ok, d)
	}
}

// 只有安装体积也算有内容（旧条目可能只有 size）。
func TestDetailSizeOnlyCounts_0662(t *testing.T) {
	if !detailHasContent(panel.PanelDetail{AppDetail: panel.PanelAppDetail{InstallSize: 1024}}) {
		t.Fatal("只有 InstallSize 也应算有内容")
	}
}
