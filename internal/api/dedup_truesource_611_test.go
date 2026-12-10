package api

import "testing"

// 0.6.611 / B-DEDUP-TRUESOURCE：已装搬运卡压过同版本真源卡。
// 真实流程（buildCatalog）：fillInstalled 给同名卡全盖已装态 →
// markInstalledCanonical 选规范卡 → applyUpstreamLineage 算搬运 →
// preferTrueSourceCanonical 真源优先 → applyDedupPolicy 隐藏非代表卡。
func dedupTrueSourcePair(mirrorUpstream, mirrorSha, srcSha string, srcLatest string, srcArchs []string) []AppInfo {
	ss := true
	return []AppInfo{
		{
			Key: "app@33205q-fndepot", AppName: "app", DisplayName: "App",
			Source: "33205q-fndepot", Installed: true, InstalledVersion: "2.0.0",
			InstalledFPKVer: "2.0.0", LatestVersion: "2.0.0", Status: "running",
			StartStop: &ss, Sha256: mirrorSha, Archs: []string{"x86"},
			WebServiceName: "app", WebPort: 38111,
		},
		{
			Key: "app@shuangji66", AppName: "app", DisplayName: "App",
			Source: "shuangji66", Installed: true, InstalledVersion: "2.0.0",
			InstalledFPKVer: "2.0.0", LatestVersion: srcLatest,
			Sha256: srcSha, Archs: srcArchs, UpstreamRepo: mirrorUpstream,
		},
	}
}

func TestPreferTrueSourceCanonical_MovesToTrueSource(t *testing.T) {
	out := dedupTrueSourcePair("", "aa", "aa", "2.0.0", []string{"x86"})
	// 真源卡不应带上游（模拟 applyUpstreamLineage 的结果）
	out[1].UpstreamRepo = ""
	markInstalledCanonical(out, nil)
	out[0].UpstreamRepo = "shuangji66/fndepot" // 溯源：搬运卡
	preferTrueSourceCanonical(out)

	if !out[1].Installed || out[0].Installed {
		t.Fatalf("安装态应迁到真源卡：mirror=%v src=%v", out[0].Installed, out[1].Installed)
	}
	if out[1].Status != "running" || out[1].WebServiceName != "app" || out[1].StartStop == nil {
		t.Fatalf("运行态/Web 入口应随安装态迁移：%+v", out[1])
	}
	if out[0].Status != "" || out[0].StartStop != nil || out[0].InstallVolume != 0 {
		t.Fatalf("原搬运卡应回到未装形态：%+v", out[0])
	}

	applyDedupPolicy(out, "one")
	if out[1].Hidden {
		t.Fatal("去重档下真源卡不应被隐藏")
	}
	if !out[0].Hidden {
		t.Fatal("去重档下搬运卡应被隐藏")
	}
}

func TestPreferTrueSourceCanonical_KeepsWhenVersionDiffers(t *testing.T) {
	out := dedupTrueSourcePair("", "aa", "aa", "1.9.0", []string{"x86"})
	markInstalledCanonical(out, nil)
	out[0].UpstreamRepo = "shuangji66/fndepot"
	preferTrueSourceCanonical(out)
	if !out[0].Installed || out[1].Installed {
		t.Fatalf("版本不同不应换主：mirror=%v src=%v", out[0].Installed, out[1].Installed)
	}
}

func TestPreferTrueSourceCanonical_KeepsWhenNotInstallable(t *testing.T) {
	out := dedupTrueSourcePair("", "aa", "aa", "2.0.0", []string{"arm"})
	markInstalledCanonical(out, nil)
	out[0].UpstreamRepo = "shuangji66/fndepot"
	preferTrueSourceCanonical(out)
	if !out[0].Installed || out[1].Installed {
		t.Fatalf("真源不可装不应换主（本机 %s）：mirror=%v src=%v", localArch(), out[0].Installed, out[1].Installed)
	}
}

func TestPreferTrueSourceCanonical_KeepsWhenShaConflicts(t *testing.T) {
	out := dedupTrueSourcePair("", "aa", "bb", "2.0.0", []string{"x86"})
	markInstalledCanonical(out, nil)
	out[0].UpstreamRepo = "shuangji66/fndepot"
	preferTrueSourceCanonical(out)
	if !out[0].Installed || out[1].Installed {
		t.Fatalf("包指纹冲突不应换主：mirror=%v src=%v", out[0].Installed, out[1].Installed)
	}
}

func TestPreferTrueSourceCanonical_NoopWhenShaUnknown(t *testing.T) {
	// 两边都没声明 sha（无法证伪）→ 允许换主，与 sha 兼容口径一致
	out := dedupTrueSourcePair("", "", "", "2.0.0", []string{"x86"})
	markInstalledCanonical(out, nil)
	out[0].UpstreamRepo = "shuangji66/fndepot"
	preferTrueSourceCanonical(out)
	if !out[1].Installed {
		t.Fatal("sha 均未声明时应允许换主")
	}
}
