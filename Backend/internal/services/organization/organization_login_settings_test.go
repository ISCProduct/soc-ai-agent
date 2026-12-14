package organization

import (
	"context"
	"errors"
	"slices"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// loginOrgRepo は学園のログインの設定のテスト用。使うメソッドだけを実装する。
type loginOrgRepo struct {
	repository.OrganizationRepository
	orgs map[uint]*models.Organization
}

func (r *loginOrgRepo) FindByID(id uint) (*models.Organization, error) {
	o, ok := r.orgs[id]
	if !ok {
		return nil, nil
	}
	cp := *o
	return &cp, nil
}

func (r *loginOrgRepo) Update(org *models.Organization) error {
	cp := *org
	r.orgs[org.ID] = &cp
	return nil
}

func (r *loginOrgRepo) ListWithLoginSettings(context.Context) ([]models.Organization, error) {
	var out []models.Organization
	for _, o := range r.orgs {
		if o.EmailDomains != "" || o.EntraTenantID != nil {
			out = append(out, *o)
		}
	}
	return out, nil
}

type samlDomainsStub struct{ cfgs []models.SchoolSAMLConfig }

func (s samlDomainsStub) ListWithDomains(context.Context) ([]models.SchoolSAMLConfig, error) {
	return s.cfgs, nil
}

func ptr[T any](v T) *T { return &v }

const (
	tenantA = "a4c016dc-3344-4772-a9f5-36f70ba1bfc0"
	tenantB = "11111111-2222-3333-4444-555555555555"
)

func newLoginSettingsService() (*OrganizationService, *loginOrgRepo) {
	repo := &loginOrgRepo{orgs: map[uint]*models.Organization{
		1: {ID: 1, Name: "学園A", Slug: "a", Status: models.OrgStatusActive, LoginMethod: models.OrgLoginNone},
		2: {ID: 2, Name: "学園B", Slug: "b", Status: models.OrgStatusActive, LoginMethod: models.OrgLoginMicrosoft,
			EmailDomains: "b.example.ac.jp", EntraTenantID: ptr(tenantB)},
	}}
	svc := NewOrganizationService(repo)
	svc.SetSAMLConfigs(samlDomainsStub{cfgs: []models.SchoolSAMLConfig{
		{SchoolID: 10, AllowedEmailDomains: "saml.example.ac.jp, other.example.ac.jp"},
	}})
	return svc, repo
}

func TestOrganizationService_UpdateLoginSettings(t *testing.T) {
	tests := []struct {
		name    string
		input   UpdateOrganizationInput
		wantErr error
		check   func(t *testing.T, o *models.Organization)
	}{
		{
			name: "Microsoft の設定を保存できる（ドメインは小文字・重複なし、テナントは小文字）",
			input: UpdateOrganizationInput{
				LoginMethod:   ptr("microsoft"),
				EmailDomains:  ptr([]string{" A.Example.ac.jp ", "a.example.ac.jp", "gn.a.example.ac.jp"}),
				EntraTenantID: ptr(" A4C016DC-3344-4772-A9F5-36F70BA1BFC0 "),
			},
			check: func(t *testing.T, o *models.Organization) {
				if o.LoginMethod != models.OrgLoginMicrosoft {
					t.Errorf("login_method = %q", o.LoginMethod)
				}
				if !slices.Equal(o.EmailDomainList(), []string{"a.example.ac.jp", "gn.a.example.ac.jp"}) {
					t.Errorf("email_domains = %q", o.EmailDomains)
				}
				if o.EntraTenantID == nil || *o.EntraTenantID != tenantA {
					t.Errorf("entra_tenant_id = %v", o.EntraTenantID)
				}
			},
		},
		{
			name:  "テナント ID を空にすると消える",
			input: UpdateOrganizationInput{EntraTenantID: ptr("")},
			check: func(t *testing.T, o *models.Organization) {
				if o.EntraTenantID != nil {
					t.Errorf("entra_tenant_id = %v", *o.EntraTenantID)
				}
			},
		},
		{name: "知らない方式は 400", input: UpdateOrganizationInput{LoginMethod: ptr("google")}, wantErr: ErrInvalidLoginMethod},
		{name: "GUID でないテナント ID は 400", input: UpdateOrganizationInput{EntraTenantID: ptr("organizations")}, wantErr: ErrInvalidEntraTenantID},
		{name: "ドメインの形でない値は 400", input: UpdateOrganizationInput{EmailDomains: ptr([]string{"a@example.ac.jp"})}, wantErr: ErrInvalidEmailDomain},
		{
			name:    "microsoft なのにテナント ID が空は 400",
			input:   UpdateOrganizationInput{LoginMethod: ptr("microsoft"), EmailDomains: ptr([]string{"a.example.ac.jp"})},
			wantErr: ErrMicrosoftLoginIncomplete,
		},
		{
			name:    "microsoft なのにドメインが空は 400",
			input:   UpdateOrganizationInput{LoginMethod: ptr("microsoft"), EntraTenantID: ptr(tenantA)},
			wantErr: ErrMicrosoftLoginIncomplete,
		},
		{
			name:    "別の学園のドメインは 409（方式を問わない）",
			input:   UpdateOrganizationInput{EmailDomains: ptr([]string{"B.example.ac.jp"})},
			wantErr: ErrEmailDomainTaken,
		},
		{
			name:    "別の学園のテナント ID は 409",
			input:   UpdateOrganizationInput{EntraTenantID: ptr(tenantB)},
			wantErr: ErrEntraTenantTaken,
		},
		{
			name: "microsoft の学園に学校の SAML のドメインは 409",
			input: UpdateOrganizationInput{
				LoginMethod: ptr("microsoft"), EmailDomains: ptr([]string{"other.example.ac.jp"}), EntraTenantID: ptr(tenantA),
			},
			wantErr: ErrEmailDomainTaken,
		},
		{
			name:  "saml の学園なら学校の SAML のドメインと重なってよい（それが振り分け先）",
			input: UpdateOrganizationInput{LoginMethod: ptr("saml"), EmailDomains: ptr([]string{"saml.example.ac.jp"})},
			check: func(t *testing.T, o *models.Organization) {
				if o.LoginMethod != models.OrgLoginSAML {
					t.Errorf("login_method = %q", o.LoginMethod)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newLoginSettingsService()
			org, err := svc.Update(context.Background(), 1, tt.input)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if repo.orgs[1].LoginMethod != models.OrgLoginNone || repo.orgs[1].EmailDomains != "" {
					t.Fatalf("拒否したのに保存された: %+v", repo.orgs[1])
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tt.check(t, org)
			tt.check(t, repo.orgs[1])
		})
	}
}

func TestOrganizationService_UpdateLoginSettings_OwnValuesAreNotConflicts(t *testing.T) {
	svc, _ := newLoginSettingsService()
	// 学園 B 自身のドメイン・テナントを保存し直しても、自分とは重複にしない
	if _, err := svc.Update(context.Background(), 2, UpdateOrganizationInput{
		EmailDomains: ptr([]string{"b.example.ac.jp"}), EntraTenantID: ptr(tenantB),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOrganizationService_UpdateMicrosoftWithoutSAMLListerFailsClosed(t *testing.T) {
	repo := &loginOrgRepo{orgs: map[uint]*models.Organization{1: {ID: 1, Name: "学園A", LoginMethod: models.OrgLoginNone}}}
	svc := NewOrganizationService(repo)
	_, err := svc.Update(context.Background(), 1, UpdateOrganizationInput{
		LoginMethod: ptr("microsoft"), EmailDomains: ptr([]string{"a.example.ac.jp"}), EntraTenantID: ptr(tenantA),
	})
	if err == nil {
		t.Fatal("SAML の設定を確かめられないのに保存できた")
	}
}

func TestOrganizationService_FindByEmailDomain(t *testing.T) {
	svc, _ := newLoginSettingsService()
	tests := []struct {
		domain string
		wantID uint
	}{
		{"b.example.ac.jp", 2},
		{"B.Example.AC.JP", 2},
		{"x.b.example.ac.jp", 0}, // サブドメインは別のドメイン
		{"unknown.example.com", 0},
		{"", 0},
	}
	for _, tt := range tests {
		t.Run(tt.domain, func(t *testing.T) {
			org, err := svc.FindByEmailDomain(context.Background(), tt.domain)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var got uint
			if org != nil {
				got = org.ID
			}
			if got != tt.wantID {
				t.Fatalf("got %d want %d", got, tt.wantID)
			}
		})
	}
}
