package source

import "testing"

// 0.6.670：版本号与设备架构解耦（实证源 wangbujiangwude/fndepot-source）。
// 该源是 FnDepot V2（无顶层 version）：oesp-fanctl / wb2api-panel 只发布 arm 包，
// 旧逻辑用 bestRelease(releases, currentArch()) 反推版本，x86 设备上无匹配包
// ⇒ 版本/下载/体积/架构全空，卡片「识别不到版本号」。

func armPkg(url string, size float64) map[string]any {
	return map[string]any{"download_url": url, "sha256": "deadbeef", "size": size}
}

func armOnlyRel() map[string]any {
	return map[string]any{
		"1.15": map[string]any{
			"updated_at": "2026-11-20T10:00:00+08:00",
			"packages":   map[string]any{"arm": armPkg("https://github.com/w/u/releases/download/v1.15/o_1.15_arm.fpk", 1800000)},
		},
		"1.16": map[string]any{
			"updated_at": "2026-12-01T10:00:00+08:00",
			"packages":   map[string]any{"arm": armPkg("https://github.com/w/u/releases/download/v1.16/o_1.16_arm.fpk", 1916000)},
		},
	}
}

// x86 设备：arm-only 应用仍要显示最新版本 + 架构清单，但不得提供本机下载链接。
func TestArmOnlyVersionOnX86_0670(t *testing.T) {
	SetArchForTest("x86")
	defer SetArchForTest("")
	a := translateEntry("oesp-fanctl", map[string]any{"platform": "arm", "releases": armOnlyRel()},
		"wangbujiangwude", "https://github.com/wangbujiangwude/fndepot-source", "")
	if a.Version != "1.16" {
		t.Fatalf("version = %q, want 1.16（版本不得依赖本机架构）", a.Version)
	}
	if a.DownloadURL != "" {
		t.Fatalf("x86 上不应给出 arm 包下载链接：%q", a.DownloadURL)
	}
	if a.Arch != "" {
		t.Fatalf("无匹配包时 arch 必须为空（不伪装可安装）：%q", a.Arch)
	}
	if len(a.Archs) != 1 || a.Archs[0] != "arm" {
		t.Fatalf("archs = %v, want [arm]（详情页要能显示仅 arm）", a.Archs)
	}
	if a.SizeBytes != 0 {
		t.Fatalf("size = %d, want 0（不能抄别的版本/架构体积）", a.SizeBytes)
	}
	if a.UpdatedAt != "2026-12-01T10:00:00+08:00" {
		t.Fatalf("updated_at = %q, want 最新版时间", a.UpdatedAt)
	}
}

// arm 设备：同一份数据照常选中 1.16 arm 包。
func TestArmOnlyVersionOnArm_0670(t *testing.T) {
	SetArchForTest("arm")
	defer SetArchForTest("")
	a := translateEntry("oesp-fanctl", map[string]any{"platform": "arm", "releases": armOnlyRel()},
		"wangbujiangwude", "https://github.com/wangbujiangwude/fndepot-source", "")
	if a.Version != "1.16" || a.Arch != "arm" || a.SizeBytes != 1916000 {
		t.Fatalf("arm 视图 = ver %q arch %q size %d", a.Version, a.Arch, a.SizeBytes)
	}
	if a.DownloadURL != "https://github.com/w/u/releases/download/v1.16/o_1.16_arm.fpk" {
		t.Fatalf("download = %q", a.DownloadURL)
	}
	if len(a.Archs) != 1 || a.Archs[0] != "arm" {
		t.Fatalf("archs = %v", a.Archs)
	}
}

// 最新版只有 arm 包、旧版有 x86 包：x86 上按可安装版展示（1.15 + x86 包），
// 不能把版本标成装不了的 1.16（否则会报永远更不了的新版更新），也不能拿
// 1.15 的下载链接去配 1.16 的版本号（版本与包必须同版）。
func TestMixedArchKeepsInstallableVersion_0670(t *testing.T) {
	SetArchForTest("x86")
	defer SetArchForTest("")
	rel := map[string]any{
		"1.15": map[string]any{"packages": map[string]any{
			"x86": armPkg("https://github.com/w/u/releases/download/v1.15/o_1.15_x86.fpk", 1700000),
		}},
		"1.16": map[string]any{"packages": map[string]any{
			"arm": armPkg("https://github.com/w/u/releases/download/v1.16/o_1.16_arm.fpk", 1916000),
		}},
	}
	a := translateEntry("oesp-fanctl", map[string]any{"releases": rel}, "s", "https://github.com/w/u", "")
	if a.Version != "1.15" {
		t.Fatalf("version = %q, want 1.15（x86 取可安装的最高版本）", a.Version)
	}
	if a.DownloadURL != "https://github.com/w/u/releases/download/v1.15/o_1.15_x86.fpk" || a.SizeBytes != 1700000 {
		t.Fatalf("必须配 1.15 的 x86 包：url=%q size=%d", a.DownloadURL, a.SizeBytes)
	}
	if a.Arch != "x86" {
		t.Fatalf("arch = %q, want x86", a.Arch)
	}
	if len(a.Archs) != 1 || a.Archs[0] != "x86" {
		t.Fatalf("archs = %v, want [x86]（只列该版本实际有包的架构）", a.Archs)
	}
}

// 顶层给出旧版便捷链接 + releases 最新版是 arm-only：版本号不得跳到 1.16。
func TestTopLevelLinkKeepsInstallableVersion_0670(t *testing.T) {
	SetArchForTest("x86")
	defer SetArchForTest("")
	rel := map[string]any{
		"1.15": map[string]any{"packages": map[string]any{
			"x86": armPkg("https://github.com/w/u/releases/download/v1.15/o_1.15_x86.fpk", 1700000),
		}},
		"1.16": map[string]any{"packages": map[string]any{
			"arm": armPkg("https://github.com/w/u/releases/download/v1.16/o_1.16_arm.fpk", 1916000),
		}},
	}
	a := translateEntry("oesp-fanctl", map[string]any{
		"download_url": "https://github.com/w/u/releases/download/v1.15/o_1.15_x86.fpk",
		"releases":     rel,
	}, "s", "https://github.com/w/u", "")
	if a.Version != "1.15" {
		t.Fatalf("version = %q, want 1.15（与顶层 x86 链接同版）", a.Version)
	}
	if a.DownloadURL != "https://github.com/w/u/releases/download/v1.15/o_1.15_x86.fpk" {
		t.Fatalf("download = %q", a.DownloadURL)
	}
}

// 正常多架构应用保持既有行为。
func TestCompatiblePackageUnchanged_0670(t *testing.T) {
	SetArchForTest("x86")
	defer SetArchForTest("")
	rel := map[string]any{
		"2.0": map[string]any{"packages": map[string]any{
			"x86": armPkg("https://x/app-x86.fpk", 3000000),
			"arm": armPkg("https://x/app-arm.fpk", 2900000),
		}},
	}
	a := translateEntry("ipsense", map[string]any{"releases": rel}, "s", "https://github.com/w/u", "")
	if a.Version != "2.0" || a.Arch != "x86" || a.DownloadURL != "https://x/app-x86.fpk" || a.SizeBytes != 3000000 {
		t.Fatalf("兼容路径回归：%+v", a)
	}
	if len(a.Archs) != 2 || a.Archs[0] != "x86" || a.Archs[1] != "arm" {
		t.Fatalf("archs = %v", a.Archs)
	}
}
