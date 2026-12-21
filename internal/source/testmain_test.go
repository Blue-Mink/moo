package source

import (
	"os"
	"testing"

	"moo/internal/netguard"
)

// TestMain：源拉取/探测测试使用 127.0.0.1 httptest 服务器；以测试用
// 任意端口 Origin 登记（生产不产生空 Port），避免被连接层 SSRF 防护误挡。
func TestMain(m *testing.M) {
	netguard.SetTrustedOrigins(func() []netguard.Origin {
		return []netguard.Origin{
			{Scheme: "http", Host: "127.0.0.1"},
			{Scheme: "http", Host: "localhost"},
			{Scheme: "https", Host: "127.0.0.1"},
			{Scheme: "https", Host: "localhost"},
		}
	})
	os.Exit(m.Run())
}
