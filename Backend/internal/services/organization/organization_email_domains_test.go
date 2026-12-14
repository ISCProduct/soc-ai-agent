package organization

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// SOCAIAGENT-987: 学園のメールのドメイン。

// emailDomainOrgRepo は学園のメールのドメインのテスト用。使うメソッドだけを実装する。
type emailDomainOrgRepo struct {
	repository.OrganizationRepository
	orgs map[uint]*models.Organization
}

func (r *emailDomainOrgRepo) FindByID(id uint) (*models.Organization, error) {
	o, ok := r.orgs[id]
	if !ok {
		return nil, nil
	}
	cp := *o
	return &cp, nil
}

func (r *emailDomainOrgRepo) Update(org *models.Organization) error {
	cp := *org
	r.orgs[org.ID] = &cp
	return nil
}

func (r *emailDomainOrgRepo) ListWithEmailDomains(context.Context) ([]models.Organization, error) {
	var out []models.Organization
	for _, o := range r.orgs {
		if o.EmailDomains != "" {
			out = append(out, *o)
		}
	}
	return out, nil
}

// UpdateWithEmailDomainCheck は本物と同じく、今の学園を check に渡し、通れば保存する。
func (r *emailDomainOrgRepo) UpdateWithEmailDomainCheck(ctx context.Context, org *models.Organization,
	check func([]models.Organization) error) error {
	orgs, _ := r.ListWithEmailDomains(ctx)
	if err := check(orgs); err != nil {
		return err
	}
	return r.Update(org)
}

func ptr[T any](v T) *T { return &v }

func newEmailDomainService() (*OrganizationService, *emailDomainOrgRepo) {
	repo := &emailDomainOrgRepo{orgs: map[uint]*models.Organization{
		1: {ID: 1, Name: "学園A", Slug: "a", Status: models.OrgStatusActive},
		2: {ID: 2, Name: "学園B", Slug: "b", Status: models.OrgStatusActive, EmailDomains: "b.example.ac.jp"},
	}}
	return NewOrganizationService(repo), repo
}

// 1件20文字前後 × 60件で1000文字を超える。
func longDomains() []string {
	out := make([]string, 0, 60)
	for i := range 60 {
		out = append(out, fmt.Sprintf("school-%03d.example.jp", i))
	}
	return out
}

func TestOrganizationService_UpdateEmailDomains(t *testing.T) {
	tests := []struct {
		name    string
		input   UpdateOrganizationInput
		wantErr error
		want    []string
	}{
		{
			name:  "小文字・前後の空白なし・重複なしで保存する",
			input: UpdateOrganizationInput{EmailDomains: ptr([]string{" A.Example.ac.jp ", "a.example.ac.jp", "gn.a.example.ac.jp"})},
			want:  []string{"a.example.ac.jp", "gn.a.example.ac.jp"},
		},
		{
			name:  "空の配列でドメインを消せる",
			input: UpdateOrganizationInput{EmailDomains: ptr([]string{})},
			want:  []string{},
		},
		{name: "メールアドレスの形は 400", input: UpdateOrganizationInput{EmailDomains: ptr([]string{"a@example.ac.jp"})}, wantErr: ErrInvalidEmailDomain},
		{name: "ドットの無い値は 400", input: UpdateOrganizationInput{EmailDomains: ptr([]string{"localhost"})}, wantErr: ErrInvalidEmailDomain},
		{name: "途中の空白は 400", input: UpdateOrganizationInput{EmailDomains: ptr([]string{"a example.ac.jp"})}, wantErr: ErrInvalidEmailDomain},
		{name: "合わせて1000文字を超えると 400", input: UpdateOrganizationInput{EmailDomains: ptr(longDomains())}, wantErr: ErrEmailDomainsTooLong},
		{
			name:    "別の学園のドメインは 409（大文字でも）",
			input:   UpdateOrganizationInput{EmailDomains: ptr([]string{"B.example.ac.jp"})},
			wantErr: ErrEmailDomainTaken,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newEmailDomainService()
			org, err := svc.Update(context.Background(), 1, tt.input)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if repo.orgs[1].EmailDomains != "" {
					t.Fatalf("拒否したのに保存された: %+v", repo.orgs[1])
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(org.EmailDomainList(), tt.want) || !slices.Equal(repo.orgs[1].EmailDomainList(), tt.want) {
				t.Fatalf("email_domains = %q / 保存 %q, want %v", org.EmailDomains, repo.orgs[1].EmailDomains, tt.want)
			}
		})
	}
}

func TestOrganizationService_UpdateEmailDomains_OwnValuesAreNotConflicts(t *testing.T) {
	svc, _ := newEmailDomainService()
	// 学園 B 自身のドメインを保存し直しても、自分とは重複にしない
	if _, err := svc.Update(context.Background(), 2, UpdateOrganizationInput{EmailDomains: ptr([]string{"b.example.ac.jp"})}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ドメインを渡さない更新（名前だけなど）では、ドメインはそのまま残る。
func TestOrganizationService_UpdateWithoutEmailDomainsKeepsDomains(t *testing.T) {
	svc, repo := newEmailDomainService()
	if _, err := svc.Update(context.Background(), 2, UpdateOrganizationInput{Name: ptr("学園B2")}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.orgs[2].EmailDomains != "b.example.ac.jp" || repo.orgs[2].Name != "学園B2" {
		t.Fatalf("保存の値が違う: %+v", repo.orgs[2])
	}
}

func TestOrganizationService_FindByEmailDomain(t *testing.T) {
	svc, _ := newEmailDomainService()
	tests := []struct {
		domain string
		wantID uint
	}{
		{"b.example.ac.jp", 2},
		{" B.Example.AC.JP ", 2},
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
