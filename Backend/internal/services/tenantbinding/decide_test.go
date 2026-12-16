package tenantbinding

import (
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-988: 判定表（親 DesignDoc §3.1）の全行＋is_admin＋未確認のメール＋J6。
func TestDecide(t *testing.T) {
	const (
		def = models.DefaultOrganizationID
		a   = uint(10) // 学園A（ドメイン a.example.ac.jp）
		b   = uint(20) // 学園B
	)
	tests := []struct {
		name string
		in   Input
		want Decision
	}{
		// ── 新規 ──
		{"新規・ドメインなし・ルート → 今と同じ（既定組織）", Input{}, Decision{Outcome: Proceed}},
		{"新規・ドメインなし・学園B（ドメイン未設定）→ B で作成", Input{HostOrgID: b}, Decision{Outcome: Proceed, OrgID: b}},
		{"新規・ドメインなし・学園B（ドメイン設定済み）→ 拒否（J6）", Input{HostOrgID: b, HostHasDomains: true}, Decision{Outcome: Reject, Reason: ReasonOutsideDomain}},
		{"新規・A のドメイン・確認済み・ルート → A で作成して A へ移す", Input{DomainOrgID: a, EmailVerified: true}, Decision{Outcome: Redirect, OrgID: a}},
		{"新規・A のドメイン・未確認・ルート → 結び付けない（既定組織）", Input{DomainOrgID: a}, Decision{Outcome: Proceed}},
		{"新規・A のドメイン・確認済み・学園A → A で作成", Input{DomainOrgID: a, EmailVerified: true, HostOrgID: a, HostHasDomains: true}, Decision{Outcome: Proceed, OrgID: a}},
		// Codex レビュー Major: ドメインを根拠に学園へ入れるのは、学園のホストでも確認済みのメールだけ
		{"新規・A のドメイン・未確認・学園A（セッションを出す経路）→ 拒否（未確認）", Input{DomainOrgID: a, HostOrgID: a, HostHasDomains: true},
			Decision{Outcome: Reject, Reason: ReasonEmailUnverified}},
		{"新規・A のドメイン・未確認・学園A（パスワードの新規登録）→ 既定組織で作り、メール認証の完了時に移す", Input{DomainOrgID: a, HostOrgID: a, HostHasDomains: true, Deferrable: true},
			Decision{Outcome: Proceed}},
		{"新規・A のドメイン・学園B → 拒否して A を案内", Input{DomainOrgID: a, EmailVerified: true, HostOrgID: b}, Decision{Outcome: Reject, OrgID: a, Reason: ReasonOtherSchool}},
		{"新規・A のドメイン・未確認・学園B → 拒否して A を案内", Input{DomainOrgID: a, HostOrgID: b, HostHasDomains: true}, Decision{Outcome: Reject, OrgID: a, Reason: ReasonOtherSchool}},

		// ── 既存 ──
		{"既存・既定組織・ドメインなし・ルート → 今と同じ", Input{Existing: true, UserOrgID: def}, Decision{Outcome: Proceed, OrgID: def}},
		{"既存・既定組織・A のドメイン・確認済み・ルート → A へ移して A へ", Input{Existing: true, UserOrgID: def, DomainOrgID: a, EmailVerified: true}, Decision{Outcome: Redirect, OrgID: a, Move: true}},
		{"既存・既定組織・A のドメイン・未確認・ルート → 移さない", Input{Existing: true, UserOrgID: def, DomainOrgID: a}, Decision{Outcome: Proceed, OrgID: def}},
		{"既存・既定組織・A のドメイン・確認済み・学園A → A へ移してそのまま使う", Input{Existing: true, UserOrgID: def, DomainOrgID: a, EmailVerified: true, HostOrgID: a}, Decision{Outcome: Proceed, OrgID: a, Move: true}},
		{"既存・既定組織・A のドメイン・未確認・学園A → 移さず拒否（今と同じ）", Input{Existing: true, UserOrgID: def, DomainOrgID: a, HostOrgID: a}, Decision{Outcome: Reject, Reason: ReasonEmailUnverified}},
		{"既存・既定組織・A のドメイン・学園B → 拒否して A を案内", Input{Existing: true, UserOrgID: def, DomainOrgID: a, EmailVerified: true, HostOrgID: b}, Decision{Outcome: Reject, OrgID: a, Reason: ReasonOtherSchool}},
		{"既存・既定組織・ドメインなし・学園B → 拒否（今と同じ）", Input{Existing: true, UserOrgID: def, HostOrgID: b}, Decision{Outcome: Reject, Reason: ReasonNotMember}},
		{"既存・学園A・ルート → A へ移る（セッションは出さない）", Input{Existing: true, UserOrgID: a, DomainOrgID: a, EmailVerified: true}, Decision{Outcome: Redirect, OrgID: a}},
		{"既存・学園A・学園A → そのまま", Input{Existing: true, UserOrgID: a, DomainOrgID: a, EmailVerified: true, HostOrgID: a}, Decision{Outcome: Proceed, OrgID: a}},
		{"既存・学園A（先生・ドメインなし）・ルート → A へ移る", Input{Existing: true, UserOrgID: a}, Decision{Outcome: Redirect, OrgID: a}},
		{"既存・学園A・学園B → 拒否して A を案内", Input{Existing: true, UserOrgID: a, DomainOrgID: a, EmailVerified: true, HostOrgID: b}, Decision{Outcome: Reject, OrgID: a, Reason: ReasonOtherSchool}},
		{"既存・学園B（手で移した）・A のドメイン・ルート → 移さない（B が正）", Input{Existing: true, UserOrgID: b, DomainOrgID: a, EmailVerified: true}, Decision{Outcome: Redirect, OrgID: b}},
		{"既存・学園B（手で移した）・A のドメイン・学園B → そのまま", Input{Existing: true, UserOrgID: b, DomainOrgID: a, EmailVerified: true, HostOrgID: b}, Decision{Outcome: Proceed, OrgID: b}},

		// ── 担当校を持つ管理者（教員）は学生と同じく扱う。ただし既定組織からは移さない（is_admin は移し替えの対象外） ──
		{"教員（is_admin・担当校あり）・学園A・ルート → A へ案内", Input{Existing: true, IsAdmin: true, UserOrgID: a}, Decision{Outcome: Redirect, OrgID: a}},
		{"教員（is_admin・担当校あり）・学園A・学園B → 拒否して A を案内", Input{Existing: true, IsAdmin: true, UserOrgID: a, HostOrgID: b}, Decision{Outcome: Reject, OrgID: a, Reason: ReasonOtherSchool}},
		{"教員（is_admin・担当校あり）・既定組織・A のドメイン・ルート → 移さない", Input{Existing: true, IsAdmin: true, UserOrgID: def, DomainOrgID: a, EmailVerified: true}, Decision{Outcome: Proceed, OrgID: def}},

		// ── システム管理者（is_admin かつ担当校0件）──
		{"is_admin・既定組織・A のドメイン・ルート → 移さない", Input{Existing: true, IsAdmin: true, IsPlatformAdmin: true, UserOrgID: def, DomainOrgID: a, EmailVerified: true}, Decision{Outcome: Proceed, OrgID: def}},
		{"is_admin・既定組織・学園B → 移さず通す", Input{Existing: true, IsAdmin: true, IsPlatformAdmin: true, UserOrgID: def, HostOrgID: b}, Decision{Outcome: Proceed, OrgID: def}},
		{"is_admin・学園A・ルート → 移さず通す", Input{Existing: true, IsAdmin: true, IsPlatformAdmin: true, UserOrgID: a}, Decision{Outcome: Proceed, OrgID: a}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Decide(tt.in); got != tt.want {
				t.Fatalf("Decide(%+v) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}
