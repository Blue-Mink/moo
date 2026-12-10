package api

import "testing"

// fnOS 1.2.1202 起，未签名/自签无效包的 update/task 必须回传
// systemParameters.signatureConfirmation = packageVerification.fingerprint，
// 否则 daemon 返回 10900（2026-12-07 真机实测）。
func TestSelfPackageVerificationConfirmation(t *testing.T) {
	cases := []struct {
		name   string
		pv     selfPackageVerification
		want   string
		wantOK bool
	}{
		{"verified-no-confirmation", selfPackageVerification{Status: "verified"}, "", true},
		{"verified-with-fingerprint-ignored", selfPackageVerification{Status: "verified", Fingerprint: "abc"}, "", true},
		{"unsigned", selfPackageVerification{Status: "unsigned", Reason: "signature_missing", Fingerprint: "abc", RequiresConfirmation: true}, "abc", true},
		{"invalid", selfPackageVerification{Status: "invalid", Reason: "signature_invalid", Fingerprint: "def", RequiresConfirmation: true}, "def", true},
		{"requires-but-no-fingerprint", selfPackageVerification{Status: "unsigned", RequiresConfirmation: true}, "", false},
	}
	for _, c := range cases {
		got, ok := c.pv.confirmation()
		if ok != c.wantOK || got != c.want {
			t.Fatalf("%s: got (%q,%v) want (%q,%v)", c.name, got, ok, c.want, c.wantOK)
		}
	}
}

func TestSelfUpdateSystemParameters(t *testing.T) {
	p, ok := selfUpdateSystemParameters(3, selfPackageVerification{Status: "verified"})
	if !ok {
		t.Fatal("verified 包不应要求确认")
	}
	if p["agreedToProtocol"] != true || p["installVolumeID"] != 3 || p["dataVolumeId"] != 3 || p["immediateStart"] != false {
		t.Fatalf("基础字段不符: %#v", p)
	}
	if _, exists := p["signatureConfirmation"]; exists {
		t.Fatalf("verified 包不应携带 signatureConfirmation: %#v", p)
	}

	p, ok = selfUpdateSystemParameters(2, selfPackageVerification{
		Status: "unsigned", Reason: "signature_missing", Fingerprint: "5aa005b2", RequiresConfirmation: true,
	})
	if !ok {
		t.Fatal("有指纹时应可确认")
	}
	if p["signatureConfirmation"] != "5aa005b2" {
		t.Fatalf("signatureConfirmation=%v want 5aa005b2", p["signatureConfirmation"])
	}
	if p["installVolumeID"] != 2 {
		t.Fatalf("installVolumeID=%v want 2", p["installVolumeID"])
	}

	if _, ok = selfUpdateSystemParameters(1, selfPackageVerification{Status: "unsigned", RequiresConfirmation: true}); ok {
		t.Fatal("要求确认但无指纹时必须中止")
	}
}
