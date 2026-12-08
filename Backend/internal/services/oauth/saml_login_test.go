package oauth

import (
	"errors"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/services/samlsso"
)

func uintPtr(v uint) *uint { return &v }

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
		wantErr error
		// 成功したときの期待
		wantCreated  bool
		wantLinked   bool
		wantPassword string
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
			name:    "登録済みの教職員は、IdP の本人で見つかればログインできる",
			id:      staff,
			byOAuth: map[string]*models.User{"saml:7:abc": {ID: 2, Email: student.Email, OrganizationID: 3, SchoolID: uintPtr(7), Role: models.UserRoleStaff}},
		},
		{
			name:         "確認済みの同じメールのアカウントには、パスワードを残して結びつける",
			id:           student,
			byEmail:      map[string]*models.User{student.Email: {ID: 3, Email: student.Email, OrganizationID: 3, Password: "hash", EmailVerifiedAt: &verified}},
			wantLinked:   true,
			wantPassword: "hash",
		},
		{
			name:         "未確認の同じメールのアカウントは、他人が先に作った恐れがあるのでパスワードを消す",
			id:           student,
			byEmail:      map[string]*models.User{student.Email: {ID: 4, Email: student.Email, OrganizationID: 3, Password: "attacker"}},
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
			name:    "別の SAML の本人に結びついたアカウントを付け替えない",
			id:      student,
			byEmail: map[string]*models.User{student.Email: {ID: 7, Email: student.Email, OrganizationID: 3, OAuthProvider: SAMLProvider, OAuthID: "7:other"}},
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
			resp, err := newOAuthTestService(repo).LoginWithSAML(tc.id, school)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if len(repo.created)+len(repo.updated) != 0 {
					t.Fatalf("失敗したのにアカウントを書き換えた: created=%d updated=%d", len(repo.created), len(repo.updated))
				}
				return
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
				if u.OAuthProvider != SAMLProvider || u.OAuthID != tc.id.SubjectKey || u.EmailVerifiedAt == nil || u.Password != tc.wantPassword || u.SchoolID == nil || *u.SchoolID != school.ID {
					t.Fatalf("結びつけた結果が違う: %+v", u)
				}
			}
		})
	}
}
