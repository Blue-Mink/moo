package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"moo/internal/platform"
)

// 0.6.664：读取队列时必须按已装版本剔除已解决条目，并落盘清掉（防 200 条上限堆积）。
func TestListManualUpdatesPrunesSolved0664(t *testing.T) {
	t.Setenv("MOO_DATA", t.TempDir())
	t.Setenv("TRIM_PKGVAR", "")
	s := &Server{}
	s.markAutoUpdateSkip("Demo", "1.0.0", "abc123", autoUpdateSkipReasonWizard, []string{"x"})

	old := listInstalledForManual
	defer func() { listInstalledForManual = old }()
	listInstalledForManual = func(context.Context) ([]platform.InstalledApp, error) {
		return []platform.InstalledApp{{AppName: "Demo", Version: "1.0.0"}}, nil
	}

	rec := httptest.NewRecorder()
	s.listManualUpdates(rec, httptest.NewRequest("GET", "/api/updates/manual", nil))
	var got struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	if got.Count != 0 {
		t.Fatalf("更新已完成，队列应清空，得到 count=%d body=%s", got.Count, rec.Body.String())
	}
	if m := s.autoUpdateSkips(); len(m) != 0 {
		t.Fatalf("失效条目应从负缓存落盘清除，仍有 %d 条", len(m))
	}
}

// 反向：未更新到目标版本时不能误删（否则横幅该显示却消失）。
func TestListManualUpdatesKeepsPending0664(t *testing.T) {
	t.Setenv("MOO_DATA", t.TempDir())
	t.Setenv("TRIM_PKGVAR", "")
	s := &Server{}
	s.markAutoUpdateSkip("Demo", "2.0.0", "abc123", autoUpdateSkipReasonWizard, nil)

	old := listInstalledForManual
	defer func() { listInstalledForManual = old }()
	listInstalledForManual = func(context.Context) ([]platform.InstalledApp, error) {
		return []platform.InstalledApp{{AppName: "Demo", Version: "1.5.0"}}, nil
	}

	rec := httptest.NewRecorder()
	s.listManualUpdates(rec, httptest.NewRequest("GET", "/api/updates/manual", nil))
	var got struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Count != 1 {
		t.Fatalf("尚未升级到目标版本，应保留 1 条，得到 %d", got.Count)
	}
}
