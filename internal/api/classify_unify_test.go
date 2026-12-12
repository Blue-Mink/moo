package api

import "testing"

// 0.6.658：同名应用多源收录时分类必须一致（nginx-web/vscode/tomato 等曾分属两类）。
func TestUnifySameAppAcrossSources(t *testing.T) {
	out := []AppInfo{
		{AppName: "nginx-web", DisplayName: "Nginx 管理器", Category: "network", Description: "可视化管理反向代理"},
		{AppName: "nginx-web", DisplayName: "Nginx 管理器", Category: "lifestyle", Description: "Nginx 管理器"},
		{AppName: "vscode", DisplayName: "VS Code", Category: "ai", Description: "代码编辑器"},
		{AppName: "vscode", DisplayName: "VS Code", Category: "devtools", Description: "现代化轻量代码编辑器"},
		{AppName: "tomato", DisplayName: "番茄小说下载器", Category: "download", Description: "番茄小说下载器"},
		{AppName: "tomato", DisplayName: "Tomato", Category: "efficiency", Description: ""},
	}
	unifyAppCategories(out)
	want := map[string]string{"nginx-web": "network", "vscode": "devtools", "tomato": "download"}
	for _, a := range out {
		if a.Category != want[a.AppName] {
			t.Errorf("%s: got %q, want %q", a.AppName, a.Category, want[a.AppName])
		}
	}
}

// 平票时：优先非 efficiency，再取简介最长，保证稳定。
func TestUnifyTieBreak(t *testing.T) {
	out := []AppInfo{
		{AppName: "foo", Category: "efficiency", Description: "很长的简介，包含更多细节与说明。"},
		{AppName: "foo", Category: "network", Description: ""},
	}
	unifyAppCategories(out)
	if out[0].Category != "network" || out[1].Category != "network" {
		t.Fatalf("tie want network, got %q/%q", out[0].Category, out[1].Category)
	}
}
