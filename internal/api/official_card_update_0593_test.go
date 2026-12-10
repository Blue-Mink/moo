package api

// official_card_update_0593_test.go —— 0.6.593（用户实报）：
// radarr@fnos-official 显示「有更新 7.0.3.10918（来自 fnos-store）」，
// 点更新却恒报「没有可更新的更高版本（当前 6.4.4.10685）」。
//
// 根因：手动 FPK 安装的应用（daemon SourceID 为空）允许跨源更新，
// 而规范卡是官方卡；官方 key 的更新动作走应用中心通道，只认官方源 /
// daemon 升级目标 → 跨源目标落在这张卡上必然失败。
//
// 0.6.593 方案 B：官方卡只按官方源版本判定更新，不接收跨源目标。
// 对照组确保「社区规范卡仍可跨源更新」不被一刀切。

import (
	"testing"

	"moo/internal/platform"
)

// 官方规范卡：跨源纠正必须跳过（上游纠正路径）。
func TestOfficialCardUpstreamCorrectionSkipped_0593(t *testing.T) {
	c := mkLineageCard("radarr@fnos-official", "radarr", OfficialSourceID, "6.4.4.10685", "conversun/fnos-apps", true)
	c.LatestVersion = "5.1.4" // 官方源自己的版本，低于已装
	c.UpstreamSource = "fnos-store"
	s := mkLineageCard("radarr@fnos-store", "radarr", "fnos-store", "7.0.3.10918", "conversun/fnos-apps", false)

	out := []AppInfo{c, s}
	hits := applyUpstreamCorrection(out, map[string]platform.InstalledApp{}, true)

	if out[0].HasUpdate {
		t.Fatalf("官方卡不应被跨源纠正点亮更新: %+v", out[0])
	}
	if out[0].AvailableVersion != "" {
		t.Fatalf("官方卡 AvailableVersion 应为空, got %q", out[0].AvailableVersion)
	}
	if out[0].UpdateFromSource != "" {
		t.Fatalf("官方卡 UpdateFromSource 应为空, got %q", out[0].UpdateFromSource)
	}
	if len(hits) != 0 {
		t.Fatalf("不应产生纠正记录, got %+v", hits)
	}
}

// 官方规范卡：同宗策略（lineage）路径同样跳过。
func TestOfficialCardLineageUpdateSkipped_0593(t *testing.T) {
	c := mkLineageCard("radarr@fnos-official", "radarr", OfficialSourceID, "6.4.4.10685", "conversun/fnos-apps", true)
	c.LatestVersion = "5.1.4"
	s := mkLineageCard("radarr@fnos-store", "radarr", "fnos-store", "7.0.3.10918", "conversun/fnos-apps", false)

	out := []AppInfo{c, s}
	applyLineageUpdates(out, "lineage", map[string]platform.InstalledApp{})

	if out[0].HasUpdate {
		t.Fatalf("官方卡不应接收同宗跨源更新: %+v", out[0])
	}
	if out[0].AvailableVersion != "" || out[0].UpdateFromSource != "" {
		t.Fatalf("官方卡更新目标应保持为空, got avail=%q src=%q",
			out[0].AvailableVersion, out[0].UpdateFromSource)
	}
}

// 对照组：社区规范卡仍可跨源更新（不得一刀切）。
func TestCommunityCardUpstreamCorrectionKept_0593(t *testing.T) {
	c := mkLineageCard("radarr@fnos-store", "radarr", "fnos-store", "6.4.4.10685", "conversun/fnos-apps", true)
	c.UpstreamSource = "rockchild2332"
	s := mkLineageCard("radarr@rockchild2332", "radarr", "rockchild2332", "7.0.3.10918", "conversun/fnos-apps", false)

	out := []AppInfo{c, s}
	applyUpstreamCorrection(out, map[string]platform.InstalledApp{}, true)

	if !out[0].HasUpdate || out[0].UpdateFromSource != "rockchild2332" {
		t.Fatalf("社区规范卡的跨源更新应保留, got %+v", out[0])
	}
}

// 对照组：社区规范卡同宗路径同样保留。
func TestCommunityCardLineageUpdateKept_0593(t *testing.T) {
	c := mkLineageCard("radarr@fnos-store", "radarr", "fnos-store", "6.4.4.10685", "conversun/fnos-apps", true)
	s := mkLineageCard("radarr@rockchild2332", "radarr", "rockchild2332", "7.0.3.10918", "conversun/fnos-apps", false)

	out := []AppInfo{c, s}
	applyLineageUpdates(out, "lineage", map[string]platform.InstalledApp{})

	if !out[0].HasUpdate || out[0].UpdateFromSource != "rockchild2332" {
		t.Fatalf("社区规范卡的同宗更新应保留, got %+v", out[0])
	}
}
