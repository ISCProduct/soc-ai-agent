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
//   - Mismatch=false: 利用者の学園のサブドメインで改めてログインしてもらう（tenant_redirect）
//   - Mismatch=true:  別の学園のサブドメインなので拒否する（tenant mismatch）。Slug は案内する学園
//
// Slug は DB で確かめた学園の slug だけ。空はルート（案内なし）。
//   - Unverified=true: 学園のドメインのメールが未確認なので、学園に入れずに拒否する（Mismatch も true）
type RedirectError struct {
	Slug       string
	Mismatch   bool
	Unverified bool
}

func (e *RedirectError) Error() string {
	if e.Unverified {
		return "tenant email not verified"
	}
	if e.Mismatch {
		return "tenant mismatch"
	}
	return "tenant_redirect"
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
	domainOrg, err := b.orgs.ResolveByEmail(ctx, email)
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
		in.HostHasDomains = len(host.EmailDomainList()) > 0
	}
	d := Decide(in)
	if d.Outcome == Reject {
		if d.Unverified {
			logResult("unverified", in.DomainOrgID, nil)
			return d, &RedirectError{Mismatch: true, Unverified: true}
		}
		logResult("mismatch", d.OrgID, nil)
		return d, b.redirectError(d.OrgID, true)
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
		return b.redirectError(d.OrgID, false)
	}
	return nil
}

// ForExisting は既存の利用者の判定。既定組織から移すときは user も書き換える。
// このホストでセッションを出してよければ nil、出さないなら *RedirectError を返す。
func (b *Binder) ForExisting(ctx context.Context, user *models.User, verified bool, hostOrgID uint) error {
	if b == nil {
		if hostOrgID != 0 && !user.IsAdmin && user.OrganizationID != hostOrgID {
			return &RedirectError{Mismatch: true}
		}
		return nil
	}
	in := Input{Existing: true, IsAdmin: user.IsAdmin, UserOrgID: user.OrganizationID, HostOrgID: hostOrgID, EmailVerified: verified}
	// ドメインを引くのは既定組織の利用者だけ（それ以外は移さず、案内も利用者の学園にする）
	if !user.IsAdmin && user.OrganizationID == defaultOrg {
		domainOrg, err := b.orgs.ResolveByEmail(ctx, user.Email)
		if err != nil {
			return err
		}
		if domainOrg != nil {
			in.DomainOrgID = domainOrg.ID
		}
	}
	d := Decide(in)
	if d.Move {
		if err := b.Move(ctx, user, d.OrgID); err != nil {
			return err
		}
	}
	switch d.Outcome {
	case Redirect:
		logResult("redirect", d.OrgID, user.SchoolID)
		return b.redirectError(d.OrgID, false)
	case Reject:
		logResult("mismatch", d.OrgID, nil)
		return b.redirectError(d.OrgID, true)
	}
	return nil
}

// Move は既定組織にいる利用者を学園 orgID へ移し、学校名から学園の学校を解決し直す。user も書き換える。
func (b *Binder) Move(ctx context.Context, user *models.User, orgID uint) error {
	schoolID := b.resolveSchoolID(user.SchoolName, orgID)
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
func (b *Binder) redirectError(orgID uint, mismatch bool) error {
	e := &RedirectError{Mismatch: mismatch}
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
