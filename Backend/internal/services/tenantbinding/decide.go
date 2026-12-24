// Package tenantbinding は、ログイン・新規登録・メール認証完了のときに、メールのドメインから
// 利用者を学園に結び付け、利用者の学園のサブドメインへ移すかを決める（SOCAIAGENT-988）。
// 判定は Decide（副作用なし）にまとめ、パスワード・Google・GitHub・メール認証完了の全経路から使う。
package tenantbinding

import "Backend/internal/models"

// Outcome は判定の結果。
type Outcome int

const (
	// Proceed はこのホストでそのまま進める（セッションを発行する）。
	Proceed Outcome = iota
	// Redirect はセッションを発行せず、OrgID の学園のサブドメインで改めてログインさせる。
	Redirect
	// Reject は拒否する（tenant mismatch）。OrgID が 0 でなければ、その学園の URL を案内する。
	Reject
)

// Input は判定に使う値。どれも呼び出し側が DB とリクエストから集める。
type Input struct {
	// Existing は既存の利用者か（false は新規作成・ゲストの本登録）。
	Existing bool
	// IsAdmin は is_admin。管理者・職員は既定組織から移さない（移し替えの対象外）。
	IsAdmin bool
	// IsPlatformAdmin はシステム管理者（is_admin かつ担当校0件。SchoolService.ResolveAccess の「無制限」と同じ定義）。
	// システム管理者だけは、どのホストでも移さず・拒否せずに通す。担当校を持つ管理者（教員）は学生と同じく扱う。
	IsPlatformAdmin bool
	// UserOrgID は既存の利用者の今の学園。
	UserOrgID uint
	// HostOrgID はホスト名（サブドメイン）の学園。0 はルート。
	HostOrgID uint
	// HostHasDomains はホストの学園にメールのドメインが設定されているか（J6）。
	HostHasDomains bool
	// DomainOrgID はメールのドメインに一致した有効な学園。0 は一致なし。
	DomainOrgID uint
	// EmailVerified はメールが確認済みか。結び付ける（作成・移す）のは確認済みのときだけ。
	EmailVerified bool
	// Deferrable は、未確認でも作ってよく、メール認証の完了時に結び付けられる経路か（パスワードの新規登録）。
	// この経路はセッションを出さないので、未確認なら既定組織で作り、認証の完了時に学園へ移す。
	Deferrable bool
}

// Decision は判定の結果。
type Decision struct {
	Outcome Outcome
	// SchoolID は、新規の利用者を結び付ける学校（メールのドメインで1校に決まったとき。Binder.ForNew が入れる）。
	// nil は決まらなかった（J2: 学園だけ結び付け、school_id は未設定のまま）。
	SchoolID *uint
	// OrgID は、新規なら作成する学園（0 は呼び出し側の既定どおり）、既存なら判定後の学園、
	// Reject なら案内する学園（0 は案内なし）。
	OrgID uint
	// Move は既存の利用者を既定組織から OrgID へ移すか。
	Move bool
	// Reason は拒否の理由（Reject のときだけ）。画面で理由に合った文を出すのに使う。
	Reason string
}

// 拒否の理由。API の応答（reason）とログイン画面の ?reason= にそのまま使う。
const (
	// ReasonOtherSchool は、別の学園の利用者・別の学園のドメインのメールアドレス。OrgID があればその学園を案内する。
	ReasonOtherSchool = "other_school"
	// ReasonEmailUnverified は、この学園のドメインのメールだが確認が済んでいない。
	ReasonEmailUnverified = "email_unverified"
	// ReasonOutsideDomain は、ドメインを設定した学園のサブドメインで、この学園のドメインではないメールでの新規登録（J6）。
	ReasonOutsideDomain = "outside_domain"
	// ReasonNotMember は、この学園の利用者ではない（どの学園のドメインでもない既存の利用者など）。
	ReasonNotMember = "not_member"
)

const defaultOrg = models.DefaultOrganizationID

// Decide は判定表（親 DesignDoc §3.1）に従って結果を返す。副作用はない。
func Decide(in Input) Decision {
	d, t := in.DomainOrgID, in.HostOrgID
	if !in.Existing {
		if t != 0 {
			switch {
			case d != 0 && d != t:
				return Decision{Outcome: Reject, OrgID: d, Reason: ReasonOtherSchool}
			case d == 0 && in.HostHasDomains:
				// J6: ドメインを設定した学園のサブドメインでは、そのドメイン以外の人は新規に登録できない
				return Decision{Outcome: Reject, Reason: ReasonOutsideDomain}
			case d == t && !in.EmailVerified:
				// ドメインを根拠に学園へ入れるのは確認済みのメールだけ（学園のホストでも同じ）。
				// パスワードの新規登録は既定組織で作って認証の完了時に移し、セッションを出す経路は拒否する
				if in.Deferrable {
					return Decision{Outcome: Proceed}
				}
				return Decision{Outcome: Reject, Reason: ReasonEmailUnverified}
			}
			return Decision{Outcome: Proceed, OrgID: t}
		}
		if d != 0 && in.EmailVerified {
			return Decision{Outcome: Redirect, OrgID: d}
		}
		return Decision{Outcome: Proceed}
	}

	u := in.UserOrgID
	if in.IsPlatformAdmin {
		return Decision{Outcome: Proceed, OrgID: u}
	}
	move := false
	// 既定組織にいる利用者だけを移す（手で別の学園に移した利用者は上書きしない。管理者・職員は移さない）
	if !in.IsAdmin && u == defaultOrg && d != 0 && in.EmailVerified && (t == 0 || t == d) {
		u, move = d, true
	}
	if t != 0 && u != t {
		switch {
		case u != defaultOrg:
			return Decision{Outcome: Reject, OrgID: u, Reason: ReasonOtherSchool}
		case d != 0 && d != t:
			return Decision{Outcome: Reject, OrgID: d, Reason: ReasonOtherSchool}
		case d == t && !in.IsAdmin && !in.EmailVerified:
			return Decision{Outcome: Reject, Reason: ReasonEmailUnverified}
		}
		return Decision{Outcome: Reject, Reason: ReasonNotMember}
	}
	if t == 0 && u != defaultOrg {
		// J4: 学園の利用者にはルートでセッションを出さず、学園のサブドメインで改めてログインしてもらう
		return Decision{Outcome: Redirect, OrgID: u, Move: move}
	}
	return Decision{Outcome: Proceed, OrgID: u, Move: move}
}
