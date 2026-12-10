package config

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

// brokenCodec 模拟「密钥损坏」：Seal/Open 一律失败。
type brokenCodec struct{}

func (brokenCodec) Seal(string) (string, error) { return "", errors.New("key broken") }
func (brokenCodec) Open(string) (string, error) { return "", errors.New("key broken") }

// P2 反向验证：加密不可用时重填凭据 → Save 必须失败，磁盘文件逐字节不变，
// 且绝不含明文；计数 saveInsecure 递增；内存实例保留明文（供用户修正后重试）。
func TestSaveRefusesPlaintextOnSealFailure(t *testing.T) {
	resetCodec(t)
	dir := t.TempDir()

	SetCodec(testSealer(t, 3))
	seed := Default()
	seed.PanelPassword = "old-pass-7x"
	if err := seed.Save(dir); err != nil {
		t.Fatalf("seed Save: %v", err)
	}
	before, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	base := SaveInsecureCount()

	SetCodec(brokenCodec{})
	cfg := Default()
	cfg.PanelPassword = "new-pass-9z"
	cfg.GithubToken = "ghp_fixture_value_0001"
	if err := cfg.Save(dir); err == nil {
		t.Fatal("加密不可用时应拒绝写盘")
	} else if !strings.Contains(err.Error(), "拒绝写盘") {
		t.Fatalf("错误文案应说明拒绝写盘: %v", err)
	}

	after, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("被拒绝的保存不得改动磁盘上的 config.json（旧密文必须保留）")
	}
	for _, plain := range []string{"new-pass-9z", "ghp_fixture_value_0001", "old-pass-7x"} {
		if strings.Contains(string(after), plain) {
			t.Fatalf("磁盘出现明文 %q", plain)
		}
	}
	if got := SaveInsecureCount(); got != base+1 {
		t.Fatalf("saveInsecure 计数应 +1，实际 %d → %d", base, got)
	}
	if cfg.PanelPassword != "new-pass-9z" {
		t.Fatal("保存失败不应改写内存明文（用户可修正密钥后重试）")
	}
}

// 无凭据可加密时不应被连带拒绝（避免「密钥坏了整个设置页都存不了」）。
func TestSaveWithoutSecretsStillWorks(t *testing.T) {
	resetCodec(t)
	dir := t.TempDir()
	SetCodec(brokenCodec{})
	cfg := Default()
	cfg.DedupPolicy = "one"
	if err := cfg.Save(dir); err != nil {
		t.Fatalf("无敏感字段时应照常保存: %v", err)
	}
}

// 通知渠道凭据加密失败同样拒绝落盘（它们也是敏感字段）。
func TestSaveRefusesOnNotifyCodecFailure(t *testing.T) {
	resetCodec(t)
	dir := t.TempDir()
	SetCodec(testSealer(t, 5))
	SetExtraCodec(func(c *Config, seal bool) (bool, error) {
		if seal {
			return false, errors.New("notify seal broken")
		}
		return false, nil
	})
	cfg := Default()
	if err := cfg.Save(dir); err == nil {
		t.Fatal("通知凭据加密失败应拒绝写盘")
	}
	if _, err := os.Stat(Path(dir)); !os.IsNotExist(err) {
		t.Fatal("被拒绝时不应创建 config.json")
	}
}
