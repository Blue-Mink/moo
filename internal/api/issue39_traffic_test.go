package api

// issue39_traffic_test.go — issue #39 背景流量修复护栏（纯收益版）：
// UI 心跳 handler、活跃/空闲两档探针常量、FPK 图标恢复原门槛。

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"moo/internal/source"
)

// TestIssue39_UIHeartbeatHandler 心跳 GET 只认可信通道（GET 免自定义头，
// 避免手机 App 经网关时带 X-Moo-Admin 的 POST 被网关 403）。
func TestIssue39_UIHeartbeatHandler(t *testing.T) {
	s := &Server{StartedAt: time.Now().Add(-40 * time.Minute)}
	req := httptest.NewRequest(http.MethodGet, "/api/ui/activity", nil)
	rec := httptest.NewRecorder()
	withUser(false, http.HandlerFunc(s.uiActivityGet)).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !s.uiInactive() {
		t.Fatalf("不可信通道应 403 且不触活: code=%d inactive=%v", rec.Code, s.uiInactive())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/ui/activity", nil)
	rec = httptest.NewRecorder()
	withUser(true, http.HandlerFunc(s.uiActivityGet)).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || s.uiInactive() {
		t.Fatalf("可信通道心跳应 200 并触活: code=%d inactive=%v", rec.Code, s.uiInactive())
	}
}

// TestIssue39_TrafficConstants 纯收益契约：
//   - 活跃探针保持原精度（gh 2MB/1536KB/10s；dk json 4MB/blob 1MB/min 256KB/10s）
//   - 空闲档为小载荷（gh 512KB/256KB/96KB/s/8s；dk 256KB/256KB/64KB/6s）
//   - 不活跃降频 ≥6h；FPK 图标门槛恢复 20MB（不再 6MB/小时预算）。
func TestIssue39_TrafficConstants(t *testing.T) {
	if ghProbeMaxBytes != 2<<20 || ghProbeMinBytes != 1536<<10 || ghProbeReadTimeout != 10*time.Second {
		t.Fatalf("gh 活跃档必须保持原精度: max=%d min=%d timeout=%s", ghProbeMaxBytes, ghProbeMinBytes, ghProbeReadTimeout)
	}
	if ghProbeIdleMaxBytes != 512<<10 || ghProbeIdleMinBytes != 256<<10 ||
		ghProbeIdleMinSpeedBPS != 96<<10 || ghProbeIdleReadTimeout != 8*time.Second {
		t.Fatalf("gh 空闲档常量不符: max=%d min=%d bps=%d timeout=%s",
			ghProbeIdleMaxBytes, ghProbeIdleMinBytes, ghProbeIdleMinSpeedBPS, ghProbeIdleReadTimeout)
	}
	if dkSpeedJSONMax != 4<<20 || dkSpeedMaxBytes != 1<<20 || dkSpeedMinBytes != 256<<10 || dkSpeedTime != 10*time.Second {
		t.Fatalf("dk 活跃档必须保持原精度: json=%d blob=%d min=%d timeout=%s",
			dkSpeedJSONMax, dkSpeedMaxBytes, dkSpeedMinBytes, dkSpeedTime)
	}
	if dkSpeedIdleJSONMax != 256<<10 || dkSpeedIdleMaxBytes != 256<<10 ||
		dkSpeedIdleMinBytes != 64<<10 || dkSpeedIdleTime != 6*time.Second {
		t.Fatalf("dk 空闲档常量不符: json=%d blob=%d min=%d timeout=%s",
			dkSpeedIdleJSONMax, dkSpeedIdleMaxBytes, dkSpeedIdleMinBytes, dkSpeedIdleTime)
	}
	if mirrorProbeIdleGap < 6*time.Hour || ghStatsIdleGap < 6*time.Hour {
		t.Fatalf("不活跃降频不足 6h: mirror=%s ghstats=%s", mirrorProbeIdleGap, ghStatsIdleGap)
	}
	if fpkIconMaxFPKBytes != 20<<20 {
		t.Fatalf("FPK 图标门槛应恢复 20MB，实际 %d", fpkIconMaxFPKBytes)
	}
}

// TestIssue39_FpkIconEligibility 图标兜底门槛（按需与后台同门槛，不再按上下文禁）。
func TestIssue39_FpkIconEligibility(t *testing.T) {
	a := &source.App{
		Source: "s", Name: "n", Version: "1", IconURL: "http://example.invalid/i.png",
		DownloadURL: "http://example.invalid/a.fpk", SizeBytes: 7 << 20,
	}
	if !iconFPKFallbackEligible(a) {
		t.Fatal("7MB（≤20MB）应允许 FPK 图标兜底")
	}
	big := *a
	big.SizeBytes = 21 << 20
	if iconFPKFallbackEligible(&big) {
		t.Fatal(">20MB 不应允许 FPK 图标兜底")
	}
	noIcon := *a
	noIcon.IconURL = ""
	if iconFPKFallbackEligible(&noIcon) {
		t.Fatal("未声明 icon_url 不应允许 FPK 图标兜底")
	}
	noDL := *a
	noDL.DownloadURL = ""
	if iconFPKFallbackEligible(&noDL) {
		t.Fatal("无下载地址不应允许 FPK 图标兜底")
	}
}
