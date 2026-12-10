package config

import (
	"errors"
	"os"
	"testing"
)

// 0.6.584（缺陷 ③ 方案丙第①步）：codec==nil 且配置含凭据时，必须计数（只观测，
// 不改变“仍明文落盘”的既有行为）；无凭据时不计数。
func TestCodecNilNewSecretRefusedNotPlaintext_0584(t *testing.T) {
	// 0.6.585 起行为升级：不再明文落盘，改为拒绝 + save_insecure 计数。
	resetCodec(t)
	dir := t.TempDir()
	cfg := Default()
	cfg.PanelPassword = "plain-count-pass"
	cfg.GithubToken = "ghp_fixture_plain_count"
	base := SaveInsecureCount()
	if err := cfg.Save(dir); !errors.Is(err, ErrPlaintextSecrets) {
		t.Fatalf("应拒绝明文落盘，实际 %v", err)
	}
	if got := SaveInsecureCount() - base; got != 1 {
		t.Fatalf("save_insecure=%d 期望 1", got)
	}
	if _, err := os.Stat(Path(dir)); !os.IsNotExist(err) {
		t.Fatal("拒绝时不应创建配置文件")
	}
}

func TestSavePlaintextNotCountedWithoutSecrets_0584(t *testing.T) {
	resetCodec(t)
	base := SavePlaintextCount()
	cfg := Default()
	if err := cfg.Save(t.TempDir()); err != nil {
		t.Fatalf("无凭据保存失败: %v", err)
	}
	if got := SavePlaintextCount() - base; got != 0 {
		t.Fatalf("无凭据不应计数：%d", got)
	}
}
