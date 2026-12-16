package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestMooInstallWizardDownloadDirField0683 锁住 0.6.683 的升级兼容修复：
// 文件夹选择器不能再复用旧字段 wizard_download_dir（0.6.680–682 把同名字段
// 从 text 改成 file，平台升级时会按新类型校验旧 app_env 里的 "downloads" 并
// 以 10000 拒绝整次升级）。新字段必须是独立名字，旧键值在本地校验中不得被
// 当作 file 字段检查。
func TestMooInstallWizardDownloadDirField0683(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "fnos", "wizard", "install"))
	if err != nil {
		t.Fatalf("读取 fnos/wizard/install 失败: %v", err)
	}
	var steps []struct {
		Items []struct {
			Type      string `json:"type"`
			Field     string `json:"field"`
			Directory *bool  `json:"directory"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &steps); err != nil {
		t.Fatalf("解析 fnos/wizard/install 失败: %v", err)
	}
	hasOld, hasPick := false, false
	for _, st := range steps {
		for _, it := range st.Items {
			switch it.Field {
			case "wizard_download_dir":
				hasOld = true
			case "wizard_download_dir_pick":
				hasPick = true
				if it.Type != "file" {
					t.Fatalf("wizard_download_dir_pick type=%q，期望 file", it.Type)
				}
				if it.Directory == nil || !*it.Directory {
					t.Fatalf("wizard_download_dir_pick 必须声明 directory=true")
				}
			}
		}
	}
	if hasOld {
		t.Fatalf("新向导不得再声明旧字段 wizard_download_dir（会按新类型校验旧 app_env 值）")
	}
	if !hasPick {
		t.Fatalf("新向导缺少 wizard_download_dir_pick 文件夹选择器字段")
	}

	params, missing, err := AutoFillWizardParams(raw)
	if err != nil {
		t.Fatalf("AutoFillWizardParams: %v", err)
	}
	if !reflect.DeepEqual(missing, []string{"wizard_license_agree"}) {
		t.Fatalf("missing=%v，期望仅 wizard_license_agree", missing)
	}
	if len(params) != 2 {
		t.Fatalf("自动填充 %d 项，期望 2 项（端口+日志路径，不含空 initValue 的文件夹字段）: %v", len(params), params)
	}
	for _, p := range params {
		if p.Key == "wizard_download_dir" || p.Key == "wizard_download_dir_pick" {
			t.Fatalf("空 initValue 的下载目录字段不应自动填充: %+v", p)
		}
	}

	// 旧 app_env 的 wizard_download_dir=downloads 必须被新校验放行（不再挂 file 校验）。
	if err := ValidateWizardFileParams(raw, []WizardParam{{Key: "wizard_download_dir", Value: "downloads"}}); err != nil {
		t.Fatalf("旧字段值不应被新 file 校验拦截: %v", err)
	}
	// 新字段仍必须拒绝相对路径。
	if err := ValidateWizardFileParams(raw, []WizardParam{{Key: "wizard_download_dir_pick", Value: "downloads"}}); err == nil {
		t.Fatalf("新字段 wizard_download_dir_pick 应拒绝相对路径 downloads")
	}
}
