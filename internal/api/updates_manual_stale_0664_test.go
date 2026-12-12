package api

import "testing"

// 0.6.664 用户实报：应用自动/手动更新完，「需手动处理」横幅还残留。
// staleSkipKeys 负责在读取队列时按平台已装版本剔除已解决的条目。
func TestStaleSkipKeys0664(t *testing.T) {
	entry := func(app, ver string) autoUpdateSkipEntry {
		return autoUpdateSkipEntry{App: app, Version: ver, Reason: autoUpdateSkipReasonWizard, Until: "2099-01-01T00:00:00Z"}
	}

	// 平台不可用：一条都不能删（宁可多显示，不误删）。
	if got := staleSkipKeys(map[string]autoUpdateSkipEntry{"k": entry("a", "1.0.0")}, nil, false); len(got) != 0 {
		t.Fatalf("known=false 不应删任何条目，得到 %v", got)
	}

	cases := []struct {
		name      string
		entry     autoUpdateSkipEntry
		installed map[string]string
		wantStale bool
	}{
		{"已装等于目标版本", entry("Demo", "1.0.0"), map[string]string{"demo": "1.0.0"}, true},
		{"已装高于目标版本", entry("Demo", "1.0.0"), map[string]string{"demo": "1.0.1"}, true},
		{"已装低于目标版本", entry("Demo", "1.1.0"), map[string]string{"demo": "1.0.0"}, false},
		{"应用已卸载", entry("Demo", "1.0.0"), map[string]string{"other": "9.9.9"}, true},
		{"已装版本为空保守保留", entry("Demo", "1.0.0"), map[string]string{"demo": ""}, false},
		{"条目目标版本为空保守保留", entry("Demo", ""), map[string]string{"demo": "2.0.0"}, false},
		{"应用名大小写不敏感", entry("Demo", "1.0.0"), map[string]string{"DEMO": "1.0.0"}, true},
		{"条目缺应用名", entry("", "1.0.0"), map[string]string{}, true},
		{"修订号也算升级完成", entry("Demo", "1.9.0"), map[string]string{"demo": "1.9.0-2"}, true},
	}
	for _, c := range cases {
		skips := map[string]autoUpdateSkipEntry{"k": c.entry}
		got := staleSkipKeys(skips, c.installed, true)
		if stale := len(got) > 0; stale != c.wantStale {
			t.Fatalf("%s: stale=%v 期望 %v（got=%v）", c.name, stale, c.wantStale, got)
		}
	}
}
