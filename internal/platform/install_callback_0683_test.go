package platform

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestInstallCallbackDownloadDir0683 用真实 fnos/cmd/install_callback 跑通三种
// 环境：新字段优先、旧字段仍可读取（兼容 CLI/旧调用方）、新字段为空时回退。
func TestInstallCallbackDownloadDir0683(t *testing.T) {
	script, err := filepath.Abs(filepath.Join("..", "..", "fnos", "cmd", "install_callback"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "new field only", env: map[string]string{"wizard_download_dir_pick": "/vol1/1000/fpk"}, want: "/vol1/1000/fpk"},
		{name: "legacy field only", env: map[string]string{"wizard_download_dir": "downloads"}, want: "downloads"},
		{name: "new field wins over legacy", env: map[string]string{
			"wizard_download_dir_pick": "/vol1/1000/fpk-new",
			"wizard_download_dir":      "downloads",
		}, want: "/vol1/1000/fpk-new"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			bin, varDir, etcDir, appDir := filepath.Join(tmp, "bin"), filepath.Join(tmp, "var"), filepath.Join(tmp, "etc"), filepath.Join(tmp, "app")
			for _, d := range []string{bin, varDir, etcDir, appDir} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(appDir, "manifest"), []byte("service_port = 38123\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			// 桩掉 psql（sync_appcenter_db）和 sleep（后台重试循环），测试绝不碰真实 DB。
			for name, body := range map[string]string{
				"psql":  "#!/bin/sh\ncat >/dev/null 2>&1 || true\nexit 0\n",
				"sleep": "#!/bin/sh\nexit 0\n",
			} {
				p := filepath.Join(bin, name)
				if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			env := []string{
				"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + tmp,
				"TRIM_APPNAME=moo", "TRIM_PKGETC=" + etcDir, "TRIM_PKGVAR=" + varDir,
				"TRIM_APPDEST=" + appDir, "TRIM_TEMP_LOGFILE=" + filepath.Join(tmp, "temp.log"),
				"TRIM_PKGVERSION=0.6.683", "TRIM_SERVICE_PORT=38123",
				"wizard_license_agree=agree", "wizard_access_port=38123", "wizard_log_path=moo.log",
			}
			for k, v := range tc.env {
				env = append(env, k+"="+v)
			}
			cmd := exec.Command("/bin/bash", script)
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("install_callback 失败: %v\n%s", err, out)
			}
			b, err := os.ReadFile(filepath.Join(varDir, "wizard-install.json"))
			if err != nil {
				t.Fatalf("读取 wizard-install.json 失败: %v", err)
			}
			var got struct {
				DownloadDir string `json:"download_dir"`
			}
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatalf("解析 wizard-install.json 失败: %v", err)
			}
			if got.DownloadDir != tc.want {
				t.Fatalf("download_dir=%q，期望 %q", got.DownloadDir, tc.want)
			}
		})
	}
}
