package terms

import "testing"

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
