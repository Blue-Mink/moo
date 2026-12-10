package config

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// 0.6.585（缺陷 ③ 收口）：codec==nil 时只拒绝「引入新明文凭据」的保存；
// 非敏感改动照常保存（写回原密文），保证可用性。

func seedSealedConfig(t *testing.T, dir string) *Config {
	t.Helper()
	resetCodec(t)
	SetCodec(testSealer(t, 11))
	cfg := Default()
	cfg.PanelPassword = "panel-plain-0585"
	cfg.GithubToken = "ghp_fixture_0585_token"
	cfg.NotifyChannels = []NotifyChannel{{ID: "ch_0585", Type: "webhook", Name: "old-name",
		Params: map[string]string{"webhook_url": "enc:v1:ZmFrZWhvb2s="}}}
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	return cfg
}

func mustNotContain(t *testing.T, raw []byte, sub string) {
	t.Helper()
	if strings.Contains(string(raw), sub) {
		t.Fatalf("磁盘出现明文 %q", sub)
	}
}

func TestCodecNilUnchangedSecretsStillSaves_0585(t *testing.T) {
	dir := t.TempDir()
	seedSealedConfig(t, dir)
	resetCodec(t) // 模拟密钥损坏：加密器未注入
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.CacheCleanDays = 7 // 非敏感字段
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("未改凭据时应允许保存（可用性）: %v", err)
	}
	raw, _ := os.ReadFile(Path(dir))
	if !strings.Contains(string(raw), "enc:v1:") {
		t.Fatal("原密文应原样保留")
	}
	mustNotContain(t, raw, "panel-plain-0585")
	mustNotContain(t, raw, "ghp_fixture_0585_token")
	mustNotContain(t, raw, "https://example.com/hook-0585")
}

func TestCodecNilNewSecretRefused_0585(t *testing.T) {
	dir := t.TempDir()
	seedSealedConfig(t, dir)
	resetCodec(t)
	cfg, _ := Load(dir)
	before, _ := os.ReadFile(Path(dir))
	base := SaveInsecureCount()
	cfg.PanelPassword = "brand-new-plain-0585"
	err := cfg.Save(dir)
	if !errors.Is(err, ErrPlaintextSecrets) {
		t.Fatalf("应返回 ErrPlaintextSecrets，实际 %v", err)
	}
	after, _ := os.ReadFile(Path(dir))
	if string(before) != string(after) {
		t.Fatal("被拒绝后磁盘配置不应变化")
	}
	if SaveInsecureCount() != base+1 {
		t.Fatalf("save_insecure 未递增")
	}
}

func TestCodecNilClearSecretAllowed_0585(t *testing.T) {
	dir := t.TempDir()
	seedSealedConfig(t, dir)
	resetCodec(t)
	cfg, _ := Load(dir)
	cfg.GithubToken = "" // 清除是安全操作
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("清除凭据应允许: %v", err)
	}
	raw, _ := os.ReadFile(Path(dir))
	if strings.Contains(string(raw), "ghp_fixture_0585_token") {
		t.Fatal("明文 token 不应出现")
	}
}

func TestCodecNilChannelParamChangeRefusedButRenameAllowed_0585(t *testing.T) {
	dir := t.TempDir()
	seedSealedConfig(t, dir)
	resetCodec(t)
	cfg, _ := Load(dir)
	// 只改名：允许
	cfg.NotifyChannels[0].Name = "new-name"
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("仅改名应允许: %v", err)
	}
	cfg2, _ := Load(dir)
	before, _ := os.ReadFile(Path(dir))
	// 改 webhook（新明文）：拒绝
	cfg2.NotifyChannels[0].Params["webhook_url"] = "https://evil.example.com/new-hook"
	if err := cfg2.Save(dir); !errors.Is(err, ErrPlaintextSecrets) {
		t.Fatalf("新增明文渠道参数应拒绝，实际 %v", err)
	}
	after, _ := os.ReadFile(Path(dir))
	if string(before) != string(after) {
		t.Fatal("被拒绝后磁盘配置不应变化")
	}
}

func TestCodecNilNoFileNewSecretRefused_0585(t *testing.T) {
	resetCodec(t)
	dir := t.TempDir()
	cfg := Default()
	cfg.GithubToken = "ghp_fixture_nofile_0585"
	if err := cfg.Save(dir); !errors.Is(err, ErrPlaintextSecrets) {
		t.Fatalf("无历史文件时新凭据应拒绝，实际 %v", err)
	}
	if _, err := os.Stat(Path(dir)); !os.IsNotExist(err) {
		t.Fatal("拒绝时不应创建配置文件")
	}
}

func TestCodecNilLegacyPlaintextStillCounted_0585(t *testing.T) {
	resetCodec(t)
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte(`{"panel_password":"legacy-plain-0585"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _ := Load(dir)
	base := SavePlaintextCount()
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("历史明文原样写回应允许（不新增暴露）: %v", err)
	}
	if SavePlaintextCount() != base+1 {
		t.Fatalf("历史明文写回应计数 save_plaintext")
	}
}
