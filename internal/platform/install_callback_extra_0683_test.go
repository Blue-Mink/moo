package platform

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 0.6.683 install_callback 补充用例：
//  1. 新旧下载目录字段都未传 → 回落默认 downloads（与旧版默认值一致）；
//  2. 含 .. 的下载目录必须被拒绝且不写出 wizard-install.json。
func TestInstallCallbackDownloadDirExtra0683(t *testing.T) {
	script, err := filepath.Abs(filepath.Join("..", "..", "fnos", "cmd", "install_callback"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, extra map[string]string) (string, string, string, error) {
		t.Helper()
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
		for name, body := range map[string]string{
			"psql":  "#!/bin/sh\ncat >/dev/null 2>&1 || true\nexit 0\n",
			"sleep": "#!/bin/sh\nexit 0\n",
		} {
			if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		tempLog := filepath.Join(tmp, "temp.log")
		env := []string{
			"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + tmp,
			"TRIM_APPNAME=moo", "TRIM_PKGETC=" + etcDir, "TRIM_PKGVAR=" + varDir,
			"TRIM_APPDEST=" + appDir, "TRIM_TEMP_LOGFILE=" + tempLog,
			"TRIM_PKGVERSION=0.6.683", "TRIM_SERVICE_PORT=38123",
			"wizard_license_agree=agree", "wizard_access_port=38123", "wizard_log_path=moo.log",
		}
		for k, v := range extra {
			env = append(env, k+"="+v)
		}
		cmd := exec.Command("/bin/bash", script)
		cmd.Env = env
		out, rerr := cmd.CombinedOutput()
		jsonPath := filepath.Join(varDir, "wizard-install.json")
		jsonBytes, _ := os.ReadFile(jsonPath)
		logBytes, _ := os.ReadFile(tempLog)
		return string(out), string(jsonBytes), string(logBytes), rerr
	}

	t.Run("both unset defaults to downloads", func(t *testing.T) {
		_, jsonOut, _, err := run(t, nil)
		if err != nil {
			t.Fatalf("install_callback 失败: %v", err)
		}
		var got struct {
			DownloadDir string `json:"download_dir"`
		}
		if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
			t.Fatalf("解析 wizard-install.json 失败: %v\n%s", err, jsonOut)
		}
		if got.DownloadDir != "downloads" {
			t.Fatalf("default download_dir=%q，期望 downloads", got.DownloadDir)
		}
	})

	t.Run("dotdot pick rejected", func(t *testing.T) {
		_, jsonOut, logOut, err := run(t, map[string]string{"wizard_download_dir_pick": "/vol1/../etc"})
		if err == nil {
			t.Fatalf("含 .. 的下载目录应导致非零退出；json=%s log=%s", jsonOut, logOut)
		}
		if jsonOut != "" {
			t.Fatalf("被拒时不应写出 wizard-install.json: %s", jsonOut)
		}
		if !strings.Contains(logOut, "下载目录不合法") {
			t.Fatalf("临时日志应说明下载目录不合法，实际: %q", logOut)
		}
	})
}
