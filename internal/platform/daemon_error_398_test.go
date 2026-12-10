package platform

import (
	"strings"
	"testing"
)

// 0.6.398 起 10500 会给出中文提示；本版（10500 重试）把文案精简为
// 「应用中心正忙，请稍后重试」——重试 3 次仍忙才把它交给用户。
func TestDaemonErrorHint10500(t *testing.T) {
	err := &DaemonError{Path: "/rpc/v1/install/task", Code: daemonCodeStatusUnsupported}
	msg := err.Error()
	for _, want := range []string{"10500", "应用中心正忙，请稍后重试"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("10500 错误信息缺少 %q: %q", want, msg)
		}
	}
	// 精简：不再出现旧的长文案
	if strings.Contains(msg, "当前状态不支持该操作") || strings.Contains(msg, "已安装或正在安装") {
		t.Fatalf("10500 文案未精简: %q", msg)
	}
}

// 平台自带 msg 时优先展示平台原文，不被本地提示覆盖。
func TestDaemonErrorKeepsPlatformMessage(t *testing.T) {
	err := &DaemonError{Path: "/rpc/v1/install/task", Code: daemonCodeStatusUnsupported, Msg: "busy"}
	if got := err.Error(); got != "busy（10500）" {
		t.Fatalf("平台 msg 应优先（10500 走精简格式）: %q", got)
	}
}

// 0.6.610：fnOS 1.2.1202 起未签名/自签无效的包会以 10900 拒绝。
// 必须给中文可读提示，且纳入「确定性拒绝」——否则 WaitTask 会一直等到
// 平台回收任务，用户只看到「任务结果未知」这种无法行动的文案。
func TestDaemonErrorHint10900(t *testing.T) {
	err := &DaemonError{Path: "/rpc/v1/update/task", Code: daemonCodeSignatureConfirmation}
	msg := err.Error()
	for _, want := range []string{"10900", "需要签名确认", "应用中心手动安装"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("10900 错误信息缺少 %q: %q", want, msg)
		}
	}
	if !isDeterministicReject(daemonCodeSignatureConfirmation) {
		t.Fatal("10900 应属确定性拒绝：平台已明确拒绝，不能继续等成 unknown")
	}
}
