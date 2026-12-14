package auth

import (
	"errors"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/services/email"
	"Backend/internal/services/tenantbinding"
	"Backend/internal/services/tenantbinding/bindingtest"

	"golang.org/x/crypto/bcrypt"
)

// SOCAIAGENT-988: パスワードのログイン・新規登録・メール認証完了が、学園の判別を通ることを確かめる。
// 判定と OrganizationService は本物（学園の保存先だけメモリ）。判定をモックで迂回しない。

func bindingTestUser(t *testing.T, email string, orgID uint, verified bool) *models.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	u := &models.User{ID: 1, Email: email, Password: string(hash), Name: "学生", OrganizationID: orgID, SchoolName: "A1校"}
	if verified {
		now := time.Now()
		u.EmailVerifiedAt = &now
	}
	return u
}

func TestAuthServiceLogin_TenantBinding(t *testing.T) {
	t.Setenv("APP_URL", "https://shukatsu-ai.jp")
	tests := []struct {
		name         string
		email        string
		orgID        uint
		verified     bool
		isAdmin      bool
		teacher      bool // is_admin で担当校あり（システム管理者ではない）
		host         uint
		wantErr      string // "" は成功
		wantSlug     string
		wantMoveTo   uint
		wantSchoolID *uint
	}{
		{name: "既定組織・A のドメイン・ルート → A へ移して A のサブドメインへ", email: "s@a.example.ac.jp", orgID: models.DefaultOrganizationID, verified: true,
			wantErr: "tenant_redirect", wantSlug: "a", wantMoveTo: bindingtest.OrgA, wantSchoolID: ptrUint(bindingtest.SchoolA)},
		{name: "既定組織・A のドメイン・学園A → A へ移してそのままログイン", email: "s@a.example.ac.jp", orgID: models.DefaultOrganizationID, verified: true, host: bindingtest.OrgA,
			wantMoveTo: bindingtest.OrgA, wantSchoolID: ptrUint(bindingtest.SchoolA)},
		{name: "学園A の学生・学園B → 拒否して A を案内", email: "s@a.example.ac.jp", orgID: bindingtest.OrgA, verified: true, host: bindingtest.OrgB,
			wantErr: "tenant mismatch", wantSlug: "a"},
		{name: "学園A の学生（先生も同じ）・ルート → A のサブドメインへ", email: "t@gmail.com", orgID: bindingtest.OrgA, verified: true,
			wantErr: "tenant_redirect", wantSlug: "a"},
		{name: "どの学園のドメインでもない・ルート → 今と同じ", email: "s@gmail.com", orgID: models.DefaultOrganizationID, verified: true},
		{name: "教員（is_admin・担当校あり）・学園A・ルート → A のサブドメインへ（セッションを出さない）", email: "t@gmail.com", orgID: bindingtest.OrgA, verified: true, isAdmin: true, teacher: true,
			wantErr: "tenant_redirect", wantSlug: "a"},
		{name: "教員（is_admin・担当校あり）・学園A・学園B → 拒否して A を案内", email: "t@gmail.com", orgID: bindingtest.OrgA, verified: true, isAdmin: true, teacher: true, host: bindingtest.OrgB,
			wantErr: "tenant mismatch", wantSlug: "a"},
		{name: "システム管理者・既定組織・A のドメイン・ルート → 移さない", email: "admin@a.example.ac.jp", orgID: models.DefaultOrganizationID, verified: true, isAdmin: true},
		{name: "システム管理者・学園B → 移さずにログイン", email: "admin@a.example.ac.jp", orgID: models.DefaultOrganizationID, verified: true, isAdmin: true, host: bindingtest.OrgB},
		{name: "未確認のメール → 結び付けず、メール認証を求める", email: "s@a.example.ac.jp", orgID: models.DefaultOrganizationID,
			wantErr: "email_not_verified"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binder, orgRepo := bindingtest.New()
			user := bindingTestUser(t, tt.email, tt.orgID, tt.verified)
			user.IsAdmin = tt.isAdmin
			if tt.teacher {
				orgRepo.Schools.AdminSchools[user.ID] = []models.School{{ID: bindingtest.SchoolA, OrganizationID: bindingtest.OrgA}}
			}
			svc := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)
			svc.SetTenantBinder(binder)

			resp, err := svc.Login(LoginRequest{Email: tt.email, Password: "password123"}, tt.host)
			if tt.wantErr == "" {
				if err != nil || resp == nil {
					t.Fatalf("err = %v, want ログインできる", err)
				}
			} else {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if resp != nil {
					t.Fatal("セッションを出してはいけない")
				}
			}
			var re *tenantbinding.RedirectError
			if errors.As(err, &re) && re.Slug != tt.wantSlug {
				t.Fatalf("slug = %q, want %q", re.Slug, tt.wantSlug)
			}
			if tt.wantMoveTo == 0 {
				if len(orgRepo.Moves) != 0 {
					t.Fatalf("移してはいけない: %+v", orgRepo.Moves)
				}
				return
			}
			if len(orgRepo.Moves) != 1 || orgRepo.Moves[0].OrgID != tt.wantMoveTo || !equalUintPtr(orgRepo.Moves[0].SchoolID, tt.wantSchoolID) {
				t.Fatalf("moves = %+v, want org=%d school=%v", orgRepo.Moves, tt.wantMoveTo, tt.wantSchoolID)
			}
		})
	}
}

func TestAuthServiceRegister_TenantBinding(t *testing.T) {
	tests := []struct {
		name    string
		email   string
		host    uint
		wantErr string
		wantOrg uint
	}{
		{name: "ルート・A のドメイン → 未確認なので既定組織で作る（認証完了時に移す）", email: "new@a.example.ac.jp", wantOrg: 0},
		{name: "学園A・A のドメイン → 未確認なので既定組織で作る（認証完了時に A へ移す）", email: "new@a.example.ac.jp", host: bindingtest.OrgA, wantOrg: 0},
		{name: "学園B・A のドメイン → 拒否", email: "new@a.example.ac.jp", host: bindingtest.OrgB, wantErr: "tenant mismatch"},
		{name: "学園A（ドメインあり）・ドメイン外 → 拒否（J6）", email: "new@gmail.com", host: bindingtest.OrgA, wantErr: "tenant mismatch"},
		{name: "学園C（ドメインなし）・ドメイン外 → C で作る", email: "new@gmail.com", host: bindingtest.OrgC, wantOrg: bindingtest.OrgC},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binder, _ := bindingtest.New()
			repo := &userRepoAuthStub{}
			svc := NewAuthService(repo, &pendingRepoAuthStub{}, &email.EmailService{})
			svc.SetTenantBinder(binder)
			_, err := svc.Register(RegisterRequest{Email: tt.email, Password: "password123", Name: "新規"}, tt.host, 0)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if repo.user != nil {
					t.Fatal("拒否したのに作った")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if repo.user == nil || repo.user.OrganizationID != tt.wantOrg {
				t.Fatalf("作った利用者の学園 = %+v, want %d", repo.user, tt.wantOrg)
			}
		})
	}
}

// verifyRepoStub はメール認証のトークンで利用者を返す。
type verifyRepoStub struct {
	userRepoAuthStub
}

func (r *verifyRepoStub) GetUserByVerificationToken(token string) (*models.User, error) {
	if r.user != nil && r.user.EmailVerificationToken == token {
		u := *r.user
		return &u, nil
	}
	return nil, nil
}

func TestAuthServiceVerifyEmail_BindsToDomainOrganization(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		orgID    uint
		wantMove bool
	}{
		{"既定組織・A のドメイン → 認証完了で A へ移す", "s@a.example.ac.jp", models.DefaultOrganizationID, true},
		{"既定組織・ドメイン外 → 移さない", "s@gmail.com", models.DefaultOrganizationID, false},
		{"学園C（手で移した）・A のドメイン → 移さない", "s@a.example.ac.jp", bindingtest.OrgC, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binder, orgRepo := bindingtest.New()
			user := bindingTestUser(t, tt.email, tt.orgID, false)
			user.EmailVerificationToken = "tok"
			svc := NewAuthService(&verifyRepoStub{userRepoAuthStub{user: user}}, &pendingRepoAuthStub{}, nil)
			svc.SetTenantBinder(binder)
			if err := svc.VerifyEmail("tok"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if user.EmailVerifiedAt == nil {
				t.Fatal("認証済みにならない")
			}
			if got := len(orgRepo.Moves) == 1 && orgRepo.Moves[0].OrgID == bindingtest.OrgA; got != tt.wantMove {
				t.Fatalf("moves = %+v, want move=%v", orgRepo.Moves, tt.wantMove)
			}
		})
	}
}

func ptrUint(v uint) *uint { return &v }

func equalUintPtr(a, b *uint) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
