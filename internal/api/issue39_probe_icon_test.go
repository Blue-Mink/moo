package api

// issue39_probe_icon_test.go — issue #39 纯收益版探针护栏：
// 空闲档（uiInactive 轮次）小载荷 + Range；活跃/用户触发保持原精度无 Range。

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"moo/internal/config"
)

// TestIssue39_GhProbeIdleSmallPayload 空闲档：带 Range 且只读 512KB。
func TestIssue39_GhProbeIdleSmallPayload(t *testing.T) {
	var gotRange string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		_, _ = w.Write(bytes.Repeat([]byte("x"), ghProbeIdleMaxBytes))
	}))
	defer ts.Close()
	m := newMirrorMonitor()
	m.setIdleProbe(true)
	st := m.probeGhOne(context.Background(), config.MirrorOption{Key: "test-gh", Label: "T", URL: ts.URL + "/"})
	wantRange := fmt.Sprintf("bytes=0-%d", ghProbeIdleMaxBytes-1)
	if gotRange != wantRange {
		t.Fatalf("空闲档 Range 头 = %q, want %q", gotRange, wantRange)
	}
	if st.Status != "ok" || st.SpeedBPS <= 0 {
		t.Fatalf("512KB 空闲档探针应 ok 且有速度: %+v", st)
	}
}

// TestIssue39_GhProbeActiveFullPrecision 活跃档：无 Range，门槛仍为 10s 内 1.5MB。
func TestIssue39_GhProbeActiveFullPrecision(t *testing.T) {
	var gotRange string
	var size int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		_, _ = w.Write(bytes.Repeat([]byte("x"), size))
	}))
	defer ts.Close()
	m := newMirrorMonitor()
	// 1.5MB 必须 ok
	size = ghProbeMinBytes
	st := m.probeGhOne(context.Background(), config.MirrorOption{Key: "test-gh", Label: "T", URL: ts.URL + "/"})
	if gotRange != "" {
		t.Fatalf("活跃档不应带 Range，got %q", gotRange)
	}
	if st.Status != "ok" || st.SpeedBPS <= 0 {
		t.Fatalf("活跃档 1.5MB 应 ok: %+v", st)
	}
	// 1MB（<1.5MB 门槛）必须 fail（旧精度回归）
	size = 1 << 20
	st = m.probeGhOne(context.Background(), config.MirrorOption{Key: "test-gh", Label: "T", URL: ts.URL + "/"})
	if st.Status == "ok" {
		t.Fatalf("活跃档 1MB < 1.5MB 门槛应 fail: %+v", st)
	}
}

// TestIssue39_DkProbeProfiles Docker 探针：空闲档 256KB+Range；活跃档 1MB 无 Range。
func TestIssue39_DkProbeProfiles(t *testing.T) {
	var blobRange string
	var blobSize int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/":
			w.WriteHeader(http.StatusOK)
		case "/v2/library/nginx/manifests/latest":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"layers":[{"digest":"sha256:deadbeef"}]}`))
		case "/v2/library/nginx/blobs/sha256:deadbeef":
			blobRange = r.Header.Get("Range")
			_, _ = w.Write(bytes.Repeat([]byte("y"), blobSize))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	blobSize = dkSpeedIdleMaxBytes
	if speed := dkSpeedProbeMode(context.Background(), ts.URL+"/", ts.Client(), true); speed <= 0 {
		t.Fatalf("空闲档 256KB blob 应测出速度, got %d", speed)
	}
	wantRange := fmt.Sprintf("bytes=0-%d", dkSpeedIdleMaxBytes-1)
	if blobRange != wantRange {
		t.Fatalf("空闲档 blob Range = %q, want %q", blobRange, wantRange)
	}

	blobRange = ""
	blobSize = dkSpeedMaxBytes
	if speed := dkSpeedProbe(context.Background(), ts.URL+"/", ts.Client()); speed <= 0 {
		t.Fatalf("活跃档 1MB blob 应测出速度, got %d", speed)
	}
	if blobRange != "" {
		t.Fatalf("活跃档不应带 Range，got %q", blobRange)
	}
}
