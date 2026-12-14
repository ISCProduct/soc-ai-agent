package oauth

import (
	"context"
	"errors"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/services/refreshtoken"
	"Backend/internal/services/samlsso"
)

func uintPtr(v uint) *uint { return &v }

// refreshStoreStub はセッションの失効を記録する。
type refreshStoreStub struct {
	refreshtoken.RefreshTokenStore
	revokedUsers []uint
	err          error
}

func (r *refreshStoreStub) DeleteAllByUser(_ context.Context, userID uint) error {
	r.revokedUsers = append(r.revokedUsers, userID)
	return r.err
}

// adminSchoolsStub は教職員の担当校（ユーザーID → 学校ID）。
type adminSchoolsStub map[uint][]uint

func (a adminSchoolsStub) ListSchoolsForAdmin(userID uint) ([]models.School, error) {
	var out []models.School
	for _, id := range a[userID] {
		out = append(out, models.School{ID: id, OrganizationID: 3})
	}
	return out, nil
}

func TestLoginWithSAML(t *testing.T) {
	school := &models.School{ID: 7, OrganizationID: 3, Name: "情報科学専門学校"}
	student := samlsso.Identity{SubjectKey: "7:abc", Email: "taro@st.example.ac.jp", Name: "山田 太郎"}
	staff := student
	staff.IsStaff = true
	verified := time.Now()

	cases := []struct {
		name    string
		id      samlsso.Identity
		byOAuth map[string]*models.User
		byEmail map[string]*models.User
		// 教職員の担当校（ユーザーID → 学校ID）
		adminSchools adminSchoolsStub
		wantErr      error
		// 成功したときの期待
		wantCreated  bool
		wantLinked   bool
		wantPassword string
		// 結びつけたあとも users.school_id を空のままにするか（教職員の学校は担当校で決まる）
		wantSchoolUnset bool
		wantRevoked     bool // 既存のセッションを失効させたか
		revokeErr       error
	}{
		{
			name:        "初めての学生は、学校の利用者として作る",
			id:          student,
			wantCreated: true,
		},
		{
			name:    "初めての教職員は作らない（先生の権限は管理者が付ける）",
			id:      staff,
			wantErr: ErrSAMLStaffNotRegistered,
		},
		{
			name:    "IdP の本人で見つかれば、そのアカウントでログインする",
			id:      student,
			byOAuth: map[string]*models.User{"saml:7:abc": {ID: 1, Email: student.Email, OrganizationID: 3, SchoolID: uintPtr(7)}},
		},
		{
			name:         "登録済みの教職員は、IdP の本人で見つかればログインできる",
			id:           staff,
			byOAuth:      map[string]*models.User{"saml:7:abc": {ID: 2, Email: student.Email, OrganizationID: 3, Role: models.UserRoleStaff}},
			adminSchools: adminSchoolsStub{2: {7}},
		},
		{
			name:         "担当校に入っていない学校の IdP では、教職員はログインできない",
			id:           staff,
			byOAuth:      map[string]*models.User{"saml:7:abc": {ID: 2, Email: student.Email, OrganizationID: 3, Role: models.UserRoleStaff}},
			adminSchools: adminSchoolsStub{2: {8}},
			wantErr:      ErrSAMLAccountMismatch,
		},
		{
			name:            "学校の管理者は、担当校の IdP なら同じメールのアカウントに結びつく（school_id は付けない）",
			id:              staff,
			byEmail:         map[string]*models.User{student.Email: {ID: 11, Email: student.Email, OrganizationID: 3, IsAdmin: true, Password: "hash", EmailVerifiedAt: &verified}},
			adminSchools:    adminSchoolsStub{11: {7, 8}},
			wantLinked:      true,
			wantPassword:    "hash",
			wantSchoolUnset: true,
		},
		{
			name:         "別の学校の管理者は、この学校の IdP では結びつかない",
			id:           staff,
			byEmail:      map[string]*models.User{student.Email: {ID: 12, Email: student.Email, OrganizationID: 3, IsAdmin: true, EmailVerifiedAt: &verified}},
			adminSchools: adminSchoolsStub{12: {8}},
			wantErr:      ErrSAMLAccountMismatch,
		},
		{
			name:    "担当校の無いシステム管理者は、学校の IdP ではログインできない",
			id:      staff,
			byEmail: map[string]*models.User{student.Email: {ID: 13, Email: student.Email, OrganizationID: 3, IsAdmin: true, EmailVerifiedAt: &verified}},
			wantErr: ErrSAMLAccountMismatch,
		},
		{
			name:    "IdP の本人で見つかっても、担当校の無いシステム管理者は通さない",
			id:      staff,
			byOAuth: map[string]*models.User{"saml:7:abc": {ID: 13, Email: student.Email, OrganizationID: 3, IsAdmin: true}},
			wantErr: ErrSAMLAccountMismatch,
		},
		{
			name:         "確認済みの同じメールのアカウントには、パスワードを残して結びつける",
			id:           student,
			byEmail:      map[string]*models.User{student.Email: {ID: 3, Email: student.Email, OrganizationID: 3, Password: "hash", EmailVerifiedAt: &verified}},
			wantLinked:   true,
			wantPassword: "hash",
		},
		{
			name:         "未確認の同じメールのアカウントは、他人が先に作った恐れがあるので、パスワードとセッションを消す",
			id:           student,
			byEmail:      map[string]*models.User{student.Email: {ID: 4, Email: student.Email, OrganizationID: 3, Password: "attacker", PasswordResetTokenHash: strPtr("reset")}},
			wantLinked:   true,
			wantPassword: "",
			wantRevoked:  true,
		},
		{
			name:      "セッションを消せなければ、ログインさせない",
			id:        student,
			byEmail:   map[string]*models.User{student.Email: {ID: 4, Email: student.Email, OrganizationID: 3, Password: "attacker"}},
			revokeErr: errors.New("db down"),
			wantErr:   errRevokeFailed,
		},
		{
			name:         "学校が IdP を差し替えたときは、同じ学校の SAML の本人から付け替える",
			id:           student,
			byEmail:      map[string]*models.User{student.Email: {ID: 10, Email: student.Email, OrganizationID: 3, SchoolID: uintPtr(7), OAuthProvider: SAMLProvider, OAuthID: "7:old-idp-key", EmailVerifiedAt: &verified}},
			wantLinked:   true,
			wantPassword: "",
		},
		{
			name:    "別の学園のアカウントには結びつけない",
			id:      student,
			byEmail: map[string]*models.User{student.Email: {ID: 5, Email: student.Email, OrganizationID: 9}},
			wantErr: ErrSAMLAccountMismatch,
		},
		{
			name:    "同じ学園でも別の学校のアカウントには結びつけない",
			id:      student,
			byEmail: map[string]*models.User{student.Email: {ID: 6, Email: student.Email, OrganizationID: 3, SchoolID: uintPtr(8)}},
			wantErr: ErrSAMLAccountMismatch,
		},
		{
			name:    "別の学校の SAML の本人に結びついたアカウントを付け替えない",
			id:      student,
			byEmail: map[string]*models.User{student.Email: {ID: 7, Email: student.Email, OrganizationID: 3, OAuthProvider: SAMLProvider, OAuthID: "8:other"}},
			wantErr: ErrSAMLAccountMismatch,
		},
		{
			name:    "退会したアカウントではログインできない",
			id:      student,
			byOAuth: map[string]*models.User{"saml:7:abc": {ID: 8, Email: student.Email, OrganizationID: 3, WithdrawnAt: &verified}},
			wantErr: ErrSAMLAccountWithdrawn,
		},
		{
			name:    "IdP の本人で見つかっても、別の学校に移ったアカウントは通さない",
			id:      student,
			byOAuth: map[string]*models.User{"saml:7:abc": {ID: 9, Email: student.Email, OrganizationID: 3, SchoolID: uintPtr(8)}},
			wantErr: ErrSAMLAccountMismatch,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &oauthUserRepoStub{byOAuth: tc.byOAuth, byEmail: tc.byEmail}
			store := &refreshStoreStub{err: tc.revokeErr}
			svc := newOAuthTestService(repo)
			svc.SetRefreshTokenService(refreshtoken.NewRefreshTokenService(store))
			svc.SetAdminSchools(tc.adminSchools)
			resp, err := svc.LoginWithSAML(tc.id, school)
			if tc.wantErr == errRevokeFailed {
				// 失効の失敗はログインの失敗にする（攻撃者のセッションを残したまま本人を入れない）
				if err == nil || resp != nil {
					t.Fatalf("セッションを消せないのにログインさせた: err=%v", err)
				}
				// 結びつけていなければ、次のログインでもまたセッションを消しにいく
				if len(repo.updated) != 0 {
					t.Fatalf("セッションを消す前に結びつけた: %+v", repo.updated[0])
				}
				return
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if len(repo.created)+len(repo.updated) != 0 {
					t.Fatalf("失敗したのにアカウントを書き換えた: created=%d updated=%d", len(repo.created), len(repo.updated))
				}
				return
			}
			if got := len(store.revokedUsers) > 0; got != tc.wantRevoked {
				t.Fatalf("revoked = %v, want %v", store.revokedUsers, tc.wantRevoked)
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if resp.Email != tc.id.Email || resp.OAuthProvider != SAMLProvider {
				t.Fatalf("resp = %+v", resp)
			}
			if got := len(repo.created) == 1; got != tc.wantCreated {
				t.Fatalf("created = %d, want %v", len(repo.created), tc.wantCreated)
			}
			if tc.wantCreated {
				u := repo.created[0]
				if u.Role != models.UserRoleStudent || u.SchoolID == nil || *u.SchoolID != school.ID || u.OrganizationID != school.OrganizationID || u.EmailVerifiedAt == nil || u.OAuthID != tc.id.SubjectKey {
					t.Fatalf("作ったアカウントが違う: %+v", u)
				}
			}
			if got := len(repo.updated) == 1; got != tc.wantLinked {
				t.Fatalf("updated = %d, want %v", len(repo.updated), tc.wantLinked)
			}
			if tc.wantLinked {
				u := repo.updated[0]
				if u.OAuthProvider != SAMLProvider || u.OAuthID != tc.id.SubjectKey || u.EmailVerifiedAt == nil || u.Password != tc.wantPassword {
					t.Fatalf("結びつけた結果が違う: %+v", u)
				}
				if tc.wantSchoolUnset {
					if u.SchoolID != nil {
						t.Fatalf("教職員に school_id を付けた: %+v", u)
					}
				} else if u.SchoolID == nil || *u.SchoolID != school.ID {
					t.Fatalf("結びつけた結果が違う: %+v", u)
				}
				if tc.wantRevoked && u.PasswordResetTokenHash != nil {
					t.Fatalf("結びつけた結果が違う: %+v", u)
				}
				// 認証情報を消すのは未確認だったアカウントだけ（その条件で書くよう渡す / SOCAIAGENT-968）
				if repo.resetCredentials[0] != tc.wantRevoked {
					t.Fatalf("resetCredentials = %v, want %v", repo.resetCredentials[0], tc.wantRevoked)
				}
			}
		})
	}
}

// 結びつける書き込みが 0 件（読んだ後に別の処理が行を変えた）なら、ログインさせない（SOCAIAGENT-968）。
func TestLoginWithSAML_LinkNotAppliedFailsLogin(t *testing.T) {
	school := &models.School{ID: 7, OrganizationID: 3}
	id := samlsso.Identity{SubjectKey: "7:abc", Email: "s@example.ac.jp", Name: "学生"}
	repo := &oauthUserRepoStub{
		byEmail:   map[string]*models.User{id.Email: {ID: 4, Email: id.Email, OrganizationID: 3, Password: "hash"}},
		linkStale: true,
	}
	svc := newOAuthTestService(repo)
	svc.SetRefreshTokenService(refreshtoken.NewRefreshTokenService(&refreshStoreStub{}))

	resp, err := svc.LoginWithSAML(id, school)
	if err == nil || resp != nil {
		t.Fatalf("結びつけられなかったのにログインさせた: resp=%+v err=%v", resp, err)
	}
}

func strPtr(v string) *string { return &v }

// errRevokeFailed は「セッションを消せずにログインに失敗する」ことを期待する印。
var errRevokeFailed = errors.New("revoke failed")
