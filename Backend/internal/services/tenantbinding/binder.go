package tenantbinding

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/organization"
)

// RedirectError は「このホストではセッションを出さない」ことを表す。コントローラが応答に変える。
//   - Mismatch=false: 利用者の学園のサブドメインへ移す（tenant_redirect）。ログインの経路は認証情報も返し、
//     使い捨てコードで学園へ受け渡す。受け渡せなければ学園で改めてログインしてもらう
//   - Mismatch=true:  別の学園のサブドメインなので拒否する（tenant mismatch）。Slug は案内する学園
//
// Slug は DB で確かめた学園の slug だけ。空はルート（案内なし）。
// Reason は拒否の理由（Reason* の定数。Mismatch のときだけ）。
type RedirectError struct {
	Slug     string
	Mismatch bool
	Reason   string
}

func (e *RedirectError) Error() string {
	if e.Reason == ReasonEmailUnverified {
		return "tenant email not verified"
	}
	if e.Mismatch {
		return "tenant mismatch"
	}
	return "tenant_redirect"
}

// IsHandoff は err が学園のサブドメインへの案内（Mismatch=false の *RedirectError）か。
// ログインの経路は、このときも認証情報を作り、学園のサブドメインへ受け渡せるようにする（SOCAIAGENT-988）。
func IsHandoff(err error) bool {
	var e *RedirectError
	return errors.As(err, &e) && !e.Mismatch
}

// ErrMovedConcurrently は、移そうとした利用者が判定のあとで別の学園に移っていたとき。もう一度ログインすれば通る。
var ErrMovedConcurrently = errors.New("tenant binding: user organization changed concurrently")

// Binder は判定に要る値を DB から集め、判定に従って利用者を移す。
// nil の Binder は、ドメインを見ない従来の判定（別の学園のサブドメインなら拒否）だけを行う。
type Binder struct {
	orgs    *organization.OrganizationService
	schools repository.SchoolRepository
}

func NewBinder(orgs *organization.OrganizationService, schools repository.SchoolRepository) *Binder {
	return &Binder{orgs: orgs, schools: schools}
}

// ForNew は新規作成（ゲストの本登録を含む）の判定。Reject は *RedirectError で返す。
// Proceed・Redirect のときは d.OrgID の学園で作り（0 は呼び出し側の既定どおり）、作ったあとに AfterCreate を呼ぶ。
// deferrable は、未確認でも既定組織で作ってメール認証の完了時に移せる経路（パスワードの新規登録）か。
func (b *Binder) ForNew(ctx context.Context, email string, verified, deferrable bool, hostOrgID uint) (Decision, error) {
	if b == nil {
		return Decision{Outcome: Proceed, OrgID: hostOrgID}, nil
	}
	in := Input{HostOrgID: hostOrgID, EmailVerified: verified, Deferrable: deferrable}
	domainOrg, domainSchool, err := b.orgs.ResolveByEmail(ctx, email)
	if err != nil {
		return Decision{}, err
	}
	if domainOrg != nil {
		in.DomainOrgID = domainOrg.ID
	}
	if hostOrgID != 0 {
		host, err := b.orgs.Get(hostOrgID)
		if err != nil {
			return Decision{}, err
		}
		if in.HostHasDomains, err = b.orgs.HostHasEmailDomains(ctx, host); err != nil {
			return Decision{}, err
		}
	}
	d := Decide(in)
	if d.Outcome == Reject {
		logResult("mismatch_"+d.Reason, d.OrgID, nil)
		return d, b.redirectError(d.OrgID, d.Reason)
	}
	// ドメインで決まった学校は、学園に結び付けて作るときだけ入れる（SOCAIAGENT-989）
	if domainSchool != nil && d.OrgID == domainOrg.ID {
		d.SchoolID = &domainSchool.ID
	}
	return d, nil
}

// AfterCreate は ForNew の判定で作ったあとに呼ぶ。Redirect なら *RedirectError を返す。
func (b *Binder) AfterCreate(d Decision) error {
	if b == nil || d.OrgID == 0 || d.OrgID == defaultOrg {
		return nil
	}
	if d.Outcome == Redirect {
		logResult("created", d.OrgID, nil)
		return b.redirectError(d.OrgID, "")
	}
	return nil
}

// ForExisting は既存の利用者の判定。既定組織から移すときは user も書き換える。
// このホストでセッションを出してよければ nil、出さないなら *RedirectError を返す。
func (b *Binder) ForExisting(ctx context.Context, user *models.User, verified bool, hostOrgID uint) error {
	if b == nil {
		// Binder の無い構成（テストだけ。本番は main.go で必ず注入する）は、担当校を引けないので従来の判定のまま
		if hostOrgID != 0 && !user.IsAdmin && user.OrganizationID != hostOrgID {
			return &RedirectError{Mismatch: true, Reason: ReasonOtherSchool}
		}
		return nil
	}
	platform, err := b.isPlatformAdmin(user)
	if err != nil {
		return err
	}
	in := Input{Existing: true, IsAdmin: user.IsAdmin, IsPlatformAdmin: platform, UserOrgID: user.OrganizationID, HostOrgID: hostOrgID, EmailVerified: verified}
	// ドメインを引くのは既定組織の利用者だけ（それ以外は移さず、案内も利用者の学園にする）
	var domainSchool *models.School
	if !platform && user.OrganizationID == defaultOrg {
		domainOrg, school, err := b.orgs.ResolveByEmail(ctx, user.Email)
		if err != nil {
			return err
		}
		if domainOrg != nil {
			in.DomainOrgID = domainOrg.ID
			domainSchool = school
		}
	}
	d := Decide(in)
	if d.Move {
		if err := b.Move(ctx, user, d.OrgID, schoolIDOf(domainSchool)); err != nil {
			return err
		}
	}
	switch d.Outcome {
	case Redirect:
		logResult("redirect", d.OrgID, user.SchoolID)
		return b.redirectError(d.OrgID, "")
	case Reject:
		logResult("mismatch_"+d.Reason, d.OrgID, nil)
		return b.redirectError(d.OrgID, d.Reason)
	}
	return nil
}

// isPlatformAdmin はシステム管理者（is_admin かつ担当校0件）か。SchoolService.ResolveAccess の「無制限」と同じ定義。
// 担当校を持つ管理者（教員）は学生と同じく、学園のサブドメインへの案内・別の学園での拒否の対象にする。
func (b *Binder) isPlatformAdmin(user *models.User) (bool, error) {
	if !user.IsAdmin {
		return false, nil
	}
	if b.schools == nil {
		return false, nil // 担当校を確かめられなければ、素通りにしない
	}
	schools, err := b.schools.ListSchoolsForAdmin(user.ID)
	if err != nil {
		return false, err
	}
	return len(schools) == 0, nil
}

// schoolIDOf は学校の ID。学校が決まっていなければ nil。
func schoolIDOf(s *models.School) *uint {
	if s == nil {
		return nil
	}
	return &s.ID
}

// Move は既定組織にいる利用者を学園 orgID へ移し、学校を決め直す。user も書き換える。
// 学校の優先順位は、利用者の今の school_id が移し先の学園の学校ならそのまま（上書きしない）→
// メールのドメインで決まった学校（domainSchoolID）→ 従来の学校名での解決。決まらなければ nil（J2）。
func (b *Binder) Move(ctx context.Context, user *models.User, orgID uint, domainSchoolID *uint) error {
	schoolID := b.keepSchoolID(user.SchoolID, orgID)
	if schoolID == nil {
		schoolID = domainSchoolID
	}
	if schoolID == nil {
		schoolID = b.resolveSchoolID(user.SchoolName, orgID)
	}
	moved, err := b.orgs.MoveUserFromDefault(ctx, user.ID, orgID, schoolID)
	if err != nil {
		return err
	}
	if !moved {
		return ErrMovedConcurrently
	}
	user.OrganizationID = orgID
	user.SchoolID = schoolID
	logResult("moved", orgID, schoolID)
	return nil
}

// keepSchoolID は利用者がすでに持っている school_id が移し先の学園の学校なら、それを返す。そうでなければ nil。
func (b *Binder) keepSchoolID(current *uint, orgID uint) *uint {
	if b.schools == nil || current == nil {
		return nil
	}
	school, err := b.schools.FindByID(*current)
	if err != nil || school == nil || school.OrganizationID != orgID {
		return nil
	}
	return current
}

// resolveSchoolID は学校名を学園の学校に解決する（AuthService.resolveSchoolID と同じ照合）。決まらなければ nil（J2）。
func (b *Binder) resolveSchoolID(name string, orgID uint) *uint {
	name = strings.TrimSpace(name)
	if b.schools == nil || name == "" {
		return nil
	}
	school, err := b.schools.FindByName(name, orgID)
	if err != nil || school == nil || school.Status == models.SchoolStatusDisabled {
		if err != nil {
			log.Printf("[TenantBinding] school lookup failed org=%d: %v", orgID, err)
		}
		return nil
	}
	return &school.ID
}

// redirectError は案内する学園の slug を DB から引いて *RedirectError にする。既定組織・0 はルート。
// reason が空なら学園のサブドメインへの案内（tenant_redirect）、空でなければ拒否。
func (b *Binder) redirectError(orgID uint, reason string) error {
	e := &RedirectError{Mismatch: reason != "", Reason: reason}
	if orgID == 0 || orgID == defaultOrg {
		return e
	}
	org, err := b.orgs.Get(orgID)
	if err != nil {
		return err
	}
	e.Slug = org.Slug
	return e
}

// logResult は判定の結果をログに出す。メールアドレスは出さない。
func logResult(result string, orgID uint, schoolID *uint) {
	school := "none"
	if schoolID != nil {
		school = strconv.FormatUint(uint64(*schoolID), 10)
	}
	log.Printf("[TenantBinding] result=%s org=%d school=%s", result, orgID, school)
}
