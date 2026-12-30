package oauth

import (
	"errors"
	"testing"

	"Backend/internal/models"
	"Backend/internal/services/auth"
	"Backend/internal/services/tenantbinding"
	"Backend/internal/services/tenantbinding/bindingtest"
	"Backend/internal/terms"
)

// SOCAIAGENT-988: Google・GitHub のログインが学園の判別を通ることを確かめる。
// 判定と OrganizationService は本物（学園の保存先だけメモリ）。判定をモックで迂回しない。

type bindingCase struct {
	name        string
	responses   map[string]fakeResponse
	repo        *oauthUserRepoStub
	host        uint
	wantErr     string // "" は成功（このホストでコードを発行する）
	wantSlug    string
	wantCreated uint // 新規に作った利用者の学園（0 は作らない）
	wantMoveTo  uint
	wantSchool  uint // 新規に作った利用者の学校（0 は未設定）。既存の利用者の移し先の学校も見る
	teacherID   uint // 担当校を持たせる管理者（0 はなし）
}

func runBindingCases(t *testing.T, provider string, cases []bindingCase) {
	t.Helper()
	t.Setenv("USER_SECRET", userSecret)
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeProvider{t: t, responses: tt.responses}
			binder, orgRepo := bindingtest.New()
			if tt.teacherID != 0 {
				orgRepo.Schools.AdminSchools[tt.teacherID] = []models.School{{ID: bindingtest.SchoolA, OrganizationID: bindingtest.OrgA}}
			}
			svc := newOAuthTestService(tt.repo, terms.Policy{})
			svc.SetTenantBinder(binder)

			var err error
			var resp *auth.AuthResponse
			if provider == "google" {
				resp, err = svc.HandleGoogleCallback(fake.ctx(), "code", tt.host)
			} else {
				resp, err = svc.HandleGitHubCallback(fake.ctx(), "code", tt.host)
			}
			// 学園への案内（tenant_redirect）は、学園へ受け渡す認証情報も返す。拒否は返さない（SOCAIAGENT-988）
			if tt.wantErr == "tenant_redirect" && (resp == nil || resp.UserToken == "") {
				t.Fatalf("resp = %+v, want 受け渡す認証情報", resp)
			}
			if tt.wantErr != "" && tt.wantErr != "tenant_redirect" && resp != nil {
				t.Fatal("拒否なのに認証情報を返した")
			}
			if tt.wantErr == "" && err != nil {
				t.Fatalf("err = %v, want ログインできる", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if tt.wantErr != "" && tt.wantCreated == 0 && len(tt.repo.created) != 0 {
				t.Fatalf("拒否したのに作った: %+v", tt.repo.created[0])
			}
			var re *tenantbinding.RedirectError
			if errors.As(err, &re) && re.Slug != tt.wantSlug {
				t.Fatalf("slug = %q, want %q", re.Slug, tt.wantSlug)
			}
			switch {
			case tt.wantCreated != 0:
				if len(tt.repo.created) != 1 || tt.repo.created[0].OrganizationID != tt.wantCreated {
					t.Fatalf("created = %+v, want 学園 %d", tt.repo.created, tt.wantCreated)
				}
			case len(tt.repo.created) != 0 && tt.repo.created[0].OrganizationID != 0:
				t.Fatalf("学園に結び付けてはいけない: %+v", tt.repo.created[0])
			}
			if tt.wantCreated != 0 {
				got := tt.repo.created[0].SchoolID
				if (tt.wantSchool == 0) != (got == nil) || (got != nil && *got != tt.wantSchool) {
					t.Fatalf("作った利用者の学校 = %v, want %d", got, tt.wantSchool)
				}
			}
			if tt.wantSchool != 0 && tt.wantMoveTo != 0 && (orgRepo.Moves[0].SchoolID == nil || *orgRepo.Moves[0].SchoolID != tt.wantSchool) {
				t.Fatalf("移し先の学校 = %v, want %d", orgRepo.Moves[0].SchoolID, tt.wantSchool)
			}
			if tt.wantMoveTo == 0 && len(orgRepo.Moves) != 0 {
				t.Fatalf("移してはいけない: %+v", orgRepo.Moves)
			}
			if tt.wantMoveTo != 0 && (len(orgRepo.Moves) != 1 || orgRepo.Moves[0].OrgID != tt.wantMoveTo) {
				t.Fatalf("moves = %+v, want %d", orgRepo.Moves, tt.wantMoveTo)
			}
			fake.checkBodies(t)
		})
	}
}

func TestHandleGoogleCallback_TenantBinding(t *testing.T) {
	info := func(email string, verified bool) fakeResponse {
		v := "false"
		if verified {
			v = "true"
		}
		return fakeResponse{200, `{"id":"g-1","email":"` + email + `","verified_email":` + v + `,"name":"学生"}`}
	}
	resp := func(email string) map[string]fakeResponse {
		return map[string]fakeResponse{fakeTokenURL: okToken, googleUserInfoURL: info(email, true)}
	}
	existing := func(orgID uint, email string) *oauthUserRepoStub {
		return &oauthUserRepoStub{byOAuth: map[string]*models.User{"google:g-1": {ID: 6, Email: email, OrganizationID: orgID}}}
	}
	runBindingCases(t, "google", []bindingCase{
		{name: "新規・A のドメイン・ルート → A で作り、A のサブドメインへ（コードは出さない）", responses: resp("s@a.example.ac.jp"),
			repo: &oauthUserRepoStub{}, wantErr: "tenant_redirect", wantSlug: "a", wantCreated: bindingtest.OrgA},
		{name: "新規・A1 のドメイン・ルート → A・A1 で作り、A のサブドメインへ（SOCAIAGENT-989）", responses: resp("s@a1.example.ac.jp"),
			repo: &oauthUserRepoStub{}, wantErr: "tenant_redirect", wantSlug: "a", wantCreated: bindingtest.OrgA, wantSchool: bindingtest.SchoolA},
		{name: "既存・既定組織・A1 のドメイン・ルート → A・A1 へ移す（SOCAIAGENT-989）", responses: resp("s@a1.example.ac.jp"),
			repo: existing(models.DefaultOrganizationID, "s@a1.example.ac.jp"), wantErr: "tenant_redirect", wantSlug: "a", wantMoveTo: bindingtest.OrgA, wantSchool: bindingtest.SchoolA},
		{name: "新規・A のドメイン・学園A → A で作ってログイン（学校は未設定）", responses: resp("s@a.example.ac.jp"),
			repo: &oauthUserRepoStub{}, host: bindingtest.OrgA, wantCreated: bindingtest.OrgA},
		{name: "新規・A のドメイン・学園B → 拒否して A を案内（作らない）", responses: resp("s@a.example.ac.jp"),
			repo: &oauthUserRepoStub{}, host: bindingtest.OrgB, wantErr: "tenant mismatch", wantSlug: "a"},
		{name: "新規・ドメイン外・学園A（ドメインあり）→ 拒否（J6）", responses: resp("s@gmail.com"),
			repo: &oauthUserRepoStub{}, host: bindingtest.OrgA, wantErr: "tenant mismatch"},
		{name: "既存・既定組織・A のドメイン・ルート → A へ移して A のサブドメインへ", responses: resp("s@a.example.ac.jp"),
			repo: existing(models.DefaultOrganizationID, "s@a.example.ac.jp"), wantErr: "tenant_redirect", wantSlug: "a", wantMoveTo: bindingtest.OrgA},
		{name: "既存・学園A・学園B → 拒否して A を案内", responses: resp("s@a.example.ac.jp"),
			repo: existing(bindingtest.OrgA, "s@a.example.ac.jp"), host: bindingtest.OrgB, wantErr: "tenant mismatch", wantSlug: "a"},
		{name: "既存・学園A・学園A → そのままログイン", responses: resp("s@a.example.ac.jp"),
			repo: existing(bindingtest.OrgA, "s@a.example.ac.jp"), host: bindingtest.OrgA},
		{name: "教員（is_admin・担当校あり）・学園A・学園B → 拒否して A を案内", responses: resp("t@a.example.ac.jp"),
			repo: &oauthUserRepoStub{byOAuth: map[string]*models.User{"google:g-1": {ID: 6, Email: "t@a.example.ac.jp", OrganizationID: bindingtest.OrgA, IsAdmin: true}}},
			host: bindingtest.OrgB, wantErr: "tenant mismatch", wantSlug: "a", teacherID: 6},
		{name: "システム管理者（is_admin・担当校なし）・学園B → そのままログイン", responses: resp("t@a.example.ac.jp"),
			repo: &oauthUserRepoStub{byOAuth: map[string]*models.User{"google:g-1": {ID: 6, Email: "t@a.example.ac.jp", OrganizationID: bindingtest.OrgA, IsAdmin: true}}},
			host: bindingtest.OrgB},
		{name: "既存・ドメイン外・ルート → 今と同じ", responses: resp("s@gmail.com"),
			repo: existing(models.DefaultOrganizationID, "s@gmail.com")},
	})
}

func TestHandleGitHubCallback_TenantBinding(t *testing.T) {
	user := fakeResponse{200, `{"id":42,"login":"octo","email":"s@a.example.ac.jp"}`}
	runBindingCases(t, "github", []bindingCase{
		{
			name: "新規・公開のメールが確認済み・ルート → A で作り、A のサブドメインへ",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: user,
				githubEmailsURL: {200, `[{"email":"s@a.example.ac.jp","primary":true,"verified":true}]`}},
			repo: &oauthUserRepoStub{}, wantErr: "tenant_redirect", wantSlug: "a", wantCreated: bindingtest.OrgA,
		},
		{
			name: "新規・公開のメールが未確認・ルート → 結び付けない（既定組織で作る）",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: user,
				githubEmailsURL: {200, `[{"email":"s@a.example.ac.jp","primary":true,"verified":false}]`}},
			repo: &oauthUserRepoStub{},
		},
		{
			name: "新規・メールの一覧を取れない → 未確認として結び付けない",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: user,
				githubEmailsURL: {500, `{}`}},
			repo: &oauthUserRepoStub{},
		},
		{
			name: "新規・公開のメールが未確認・学園A → 学園に入れず拒否（未確認）",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: user,
				githubEmailsURL: {200, `[{"email":"s@a.example.ac.jp","primary":true,"verified":false}]`}},
			repo: &oauthUserRepoStub{}, host: bindingtest.OrgA, wantErr: "tenant email not verified",
		},
		{
			name: "新規・メールの一覧を取れない・学園A → 学園に入れず拒否（未確認）",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: user,
				githubEmailsURL: {500, `{}`}},
			repo: &oauthUserRepoStub{}, host: bindingtest.OrgA, wantErr: "tenant email not verified",
		},
		{
			name: "既存・既定組織・未確認 → 移さない",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: user,
				githubEmailsURL: {200, `[{"email":"s@a.example.ac.jp","primary":true,"verified":false}]`}},
			repo: &oauthUserRepoStub{byOAuth: map[string]*models.User{"github:42": {ID: 3, Email: "s@a.example.ac.jp", OrganizationID: models.DefaultOrganizationID}}},
		},
		{
			name: "既存・既定組織・確認済み（非公開のメール）・ルート → A へ移して A のサブドメインへ",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: {200, `{"id":42,"login":"octo"}`},
				githubEmailsURL: {200, `[{"email":"s@a.example.ac.jp","primary":true,"verified":true}]`}},
			repo:    &oauthUserRepoStub{byOAuth: map[string]*models.User{"github:42": {ID: 3, Email: "s@a.example.ac.jp", OrganizationID: models.DefaultOrganizationID}}},
			wantErr: "tenant_redirect", wantSlug: "a", wantMoveTo: bindingtest.OrgA,
		},
		{
			name: "既存・学園A・学園B → 拒否して A を案内",
			responses: map[string]fakeResponse{fakeTokenURL: okToken, githubUserURL: user,
				githubEmailsURL: {200, `[{"email":"s@a.example.ac.jp","primary":true,"verified":true}]`}},
			repo:    &oauthUserRepoStub{byOAuth: map[string]*models.User{"github:42": {ID: 3, Email: "s@a.example.ac.jp", OrganizationID: bindingtest.OrgA}}},
			host:    bindingtest.OrgB,
			wantErr: "tenant mismatch", wantSlug: "a",
		},
	})
}
