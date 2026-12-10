package api

import "testing"

// 2026-11-26：已下载 FPK 的「源名」反查（只读目录快照，不触发重建）。
// 0.6.589：改为候选表 + distributor 判定——同名多源时不能按目录顺序取第一个
// （用户实报：下载的是 zcc050 的 magpie 包，列表里显示 Blue-Mink）。
func TestSourceByAppName(t *testing.T) {
	s := &Server{}
	s.catalogData = []AppInfo{
		{AppName: "moo", Source: "Blue-Mink"},
		{AppName: "moo", Source: "blue-mink-moo"},
		{AppName: "QwenPaw", Source: "naspk-com/QwenPaw"},
		{AppName: "magpie", Source: "Blue-Mink"},
		{AppName: "magpie", Source: "zcc050"},
		{AppName: "Magpie", Source: "bekafka/FnDepot"},
		{AppName: "", Source: "x"},
	}
	ix := s.sourceByAppName()

	// 唯一候选：直接命中（大小写精确）
	if got := pickSource(ix.candidates("Magpie"), ""); got != "bekafka/FnDepot" {
		t.Fatalf("Magpie 唯一候选应命中 bekafka/FnDepot: %q", got)
	}
	// 同名多源 + manifest distributor 精确匹配 → 真实来源
	if got := pickSource(ix.candidates("magpie"), "zcc050"); got != "zcc050" {
		t.Fatalf("distributor=zcc050 应命中 zcc050: %q", got)
	}
	if got := pickSource(ix.candidates("magpie"), "Blue-Mink"); got != "Blue-Mink" {
		t.Fatalf("distributor=Blue-Mink 应命中 Blue-Mink: %q", got)
	}
	// 无 distributor + 多候选 → 退回目录顺序首个候选（0.6.589 回归修复：
	// 硬要求匹配会让历史包源名整列变空）
	if got := pickSource(ix.candidates("magpie"), ""); got != "Blue-Mink" {
		t.Fatalf("无 distributor 时应退回首个候选 Blue-Mink: %q", got)
	}
	// distributor 存在但对不上任何源（打包者昵称 ≠ 源名）→ 同样退回首个候选
	if got := pickSource(ix.candidates("magpie"), "尘墨成"); got != "Blue-Mink" {
		t.Fatalf("distributor 对不上时应退回首个候选: %q", got)
	}
	// 源名末段匹配（bekafka/FnDepot vs distributor=bekafka）
	if got := pickSource([]string{"bekafka/FnDepot", "other/x"}, "bekafka"); got != "bekafka/FnDepot" {
		t.Fatalf("末段匹配失败: %q", got)
	}
	// 大小写不敏感回退仍可用（daemon 名与 feed 名大小写不一致）
	if got := pickSource(ix.candidates("qwenpaw"), ""); got != "naspk-com/QwenPaw" {
		t.Fatalf("大小写归一失败: %q", got)
	}
	if got := pickSource(ix.candidates("nosource"), ""); got != "" {
		t.Fatalf("未知应用应为空: %q", got)
	}
}

// 0.6.589：下载来源侧车读写。
func TestDownloadMetaRoundTrip(t *testing.T) {
	dir := t.TempDir()
	fpk := dir + "/magpie.fpk"
	if err := writeFileForTest(fpk); err != nil {
		t.Fatal(err)
	}
	writeDownloadMeta(fpk, "magpie", "zcc050")
	m, ok := readDownloadMeta(fpk)
	if !ok || m.Source != "zcc050" || m.AppName != "magpie" {
		t.Fatalf("侧车读写错误: %+v ok=%v", m, ok)
	}
	if _, ok := readDownloadMeta(dir + "/none.fpk"); ok {
		t.Fatal("缺侧车时不应返回 ok")
	}
}

// 0.6.589：opPhase —— 只有下载阶段可取消，step 是操作种类不能当阶段用。
func TestOpPhase(t *testing.T) {
	cases := map[string]string{
		"下载安装包…":                "download",
		"下载安装包… 12.3MB/169.7MB": "download",
		"复用已下载的安装包":             "download",
		"官方云下载中 42%":            "download",
		"准备安装包…":                "",
		"暂存安装包…":                "",
		"安装 magpie 1.1.19…":     "",
		"验证安装结果…":               "",
		"下载安装包失败: timeout":      "download",
	}
	for msg, want := range cases {
		if got := opPhase(msg); got != want {
			t.Fatalf("opPhase(%q)=%q want %q", msg, got, want)
		}
	}
}
