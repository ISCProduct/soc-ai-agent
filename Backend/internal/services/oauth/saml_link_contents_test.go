package oauth

import (
	"errors"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/services/refreshtoken"
	"Backend/internal/services/samlsso"
)

// SOCAIAGENT-968 のレビュー: SAML の結びつけで書く内容。学校・名前は読んだ時点で空のときだけ埋め、
// 認証情報を消すのは読んだ時点で未確認だったときだけ。0 件（読んだ後に退会）ならログインさせない。
func TestLoginWithSAML_LinkContents(t *testing.T) {
	school := &models.School{ID: 7, OrganizationID: 3}
	id := samlsso.Identity{SubjectKey: "7:abc", Email: "s@example.ac.jp", Name: "IdP の名前"}
	verified := time.Now().Add(-time.Hour)
	other := uint(7)
	cases := []struct {
		name              string
		user              *models.User
		wantFillName      string
		wantFillSchool    bool
		wantResetCredents bool
	}{
		{"空の名前・学校を埋め、未確認なら認証情報を消す", &models.User{ID: 4, Email: id.Email, OrganizationID: 3, Password: "hash"}, "IdP の名前", true, true},
		{"名前・学校が埋まっていれば埋めない。確認済みなら消さない", &models.User{ID: 4, Email: id.Email, OrganizationID: 3, Name: "本人の名前", SchoolID: &other, EmailVerifiedAt: &verified}, "", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &oauthUserRepoStub{byEmail: map[string]*models.User{id.Email: tc.user}}
			svc := newOAuthTestService(repo)
			svc.SetRefreshTokenService(refreshtoken.NewRefreshTokenService(&refreshStoreStub{}))
			if _, err := svc.LoginWithSAML(id, school); err != nil {
				t.Fatalf("LoginWithSAML: %v", err)
			}
			if len(repo.links) != 1 {
				t.Fatalf("links = %d", len(repo.links))
			}
			l := repo.links[0]
			if l.OAuthProvider != SAMLProvider || l.OAuthID != id.SubjectKey || l.FillName != tc.wantFillName ||
				(l.FillSchoolID != nil) != tc.wantFillSchool || l.ResetCredentials != tc.wantResetCredents {
				t.Fatalf("書く内容 = %+v", l)
			}
			if tc.wantFillSchool && *l.FillSchoolID != school.ID {
				t.Fatalf("埋める学校 = %d", *l.FillSchoolID)
			}
			if tc.wantResetCredents && l.VerifiedAt.IsZero() {
				t.Fatal("確認済みにする時刻が無い")
			}
		})
	}
}

func TestLoginWithSAML_LinkNotAppliedIsWithdrawn(t *testing.T) {
	school := &models.School{ID: 7, OrganizationID: 3}
	id := samlsso.Identity{SubjectKey: "7:abc", Email: "s@example.ac.jp", Name: "学生"}
	repo := &oauthUserRepoStub{
		byEmail:   map[string]*models.User{id.Email: {ID: 4, Email: id.Email, OrganizationID: 3, Password: "hash"}},
		linkStale: true,
	}
	svc := newOAuthTestService(repo)
	svc.SetRefreshTokenService(refreshtoken.NewRefreshTokenService(&refreshStoreStub{}))
	resp, err := svc.LoginWithSAML(id, school)
	if !errors.Is(err, ErrSAMLAccountWithdrawn) || resp != nil {
		t.Fatalf("resp=%+v err=%v, want ErrSAMLAccountWithdrawn", resp, err)
	}
}
