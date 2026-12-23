package terms

import (
	"encoding/base64"
	"os"
	"testing"
)

func TestFromEnvironment(t *testing.T) {
	const body = "第1条\n利用条件 $5 と引用符 ' \" を含む。\n"
	t.Setenv("TERMS_VERSION", "2026-12-21")
	t.Setenv("TERMS_BODY", body)
	t.Setenv("TERMS_RECONSENT_ENABLED", "false")
	t.Setenv("TERMS_BODY_BASE64", "")
	if err := os.Unsetenv("TERMS_BODY_BASE64"); err != nil {
		t.Fatal(err)
	}
	if policy := FromEnvironment(); !policy.Published() || policy.Body != body || policy.ReconsentEnabled {
		t.Fatalf("本番の本文または再同意設定が不正: %+v", policy)
	}

	t.Setenv("TERMS_BODY", "")
	t.Setenv("TERMS_BODY_BASE64", base64.StdEncoding.EncodeToString([]byte(body)))
	t.Setenv("TERMS_RECONSENT_ENABLED", "true")
	if policy := FromEnvironment(); !policy.Published() || policy.Body != body || !policy.ReconsentEnabled {
		t.Fatalf("staging の本文または再同意設定が不正: %+v", policy)
	}
	t.Setenv("TERMS_BODY_BASE64", "invalid!")
	if policy := FromEnvironment(); policy.Published() || policy.ReconsentEnabled {
		t.Fatal("不正な本文で規約が公開された")
	}
}

func TestRegistrationConsent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version string
		body    string
		input   Versions
		valid   bool
	}{
		{name: "本文確定前", valid: true},
		{name: "本文なし", version: "2026-12-16", valid: true},
		{name: "日付形式が不正", version: "2026-02-30", body: "本文", valid: true},
		{name: "版指定なし", version: "2026-12-16", body: "本文"},
		{name: "旧プライバシーポリシー", version: "2026-12-16", body: "本文", input: Versions{"2026-12-16", "2026-11-18"}},
		{name: "現行の両文書", version: "2026-12-16", body: "本文", input: Versions{"2026-12-16", PrivacyVersion}, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := NewPolicy(tc.version, tc.body, true)
			accepted, err := policy.Registration(tc.input)
			if (err == nil) != tc.valid {
				t.Fatalf("Registration() error = %v, want valid = %t", err, tc.valid)
			}
			if tc.valid && accepted != tc.input {
				t.Fatalf("accepted = %+v, want %+v", accepted, tc.input)
			}
		})
	}
}
