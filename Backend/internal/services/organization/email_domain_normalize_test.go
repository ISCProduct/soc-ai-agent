package organization

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// Codex レビュー Minor: 末尾のドットは取り除き、日本語ドメイン（IDN）は Punycode にそろえて保存・照合する。
func TestNormalizeEmailDomain(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"example.ac.jp", "example.ac.jp", false},
		{" Example.AC.jp. ", "example.ac.jp", false},
		{"日本語.jp", "xn--wgv71a119e.jp", false},
		{"ＥＸＡＭＰＬＥ.ac.jp", "example.ac.jp", false}, // 全角も半角にそろう
		{"xn--wgv71a119e.jp", "xn--wgv71a119e.jp", false},
		{"a..b.jp", "", true},
		{"a@example.ac.jp", "", true},
		{"localhost", "", true},
		{".", "", true},
		{"", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := normalizeEmailDomain(tt.in)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidEmailDomain) {
					t.Fatalf("err = %v, want ErrInvalidEmailDomain", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestOrganizationService_UpdateEmailDomains_Normalizes(t *testing.T) {
	svc, repo := newEmailDomainService()
	if _, err := svc.Update(context.Background(), 1, UpdateOrganizationInput{EmailDomains: ptr([]string{"a.example.ac.jp.", "日本語.jp", "A.example.ac.jp"})}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := repo.orgs[1].EmailDomainList(); !slices.Equal(got, []string{"a.example.ac.jp", "xn--wgv71a119e.jp"}) {
		t.Fatalf("保存 = %v", got)
	}
	// 末尾のドット付きでも、別の学園のドメインとの重複を見つける
	if _, err := svc.Update(context.Background(), 1, UpdateOrganizationInput{EmailDomains: ptr([]string{"b.example.ac.jp."})}); !errors.Is(err, ErrEmailDomainTaken) {
		t.Fatalf("err = %v, want ErrEmailDomainTaken", err)
	}
}

func TestOrganizationService_FindByEmailDomain_Normalizes(t *testing.T) {
	svc, repo := newEmailDomainService()
	repo.orgs[3] = repo.orgs[2]
	delete(repo.orgs, 2)
	repo.orgs[3].ID = 3
	repo.orgs[3].EmailDomains = "b.example.ac.jp,xn--wgv71a119e.jp"
	for _, domain := range []string{"b.example.ac.jp.", "日本語.jp", "XN--WGV71A119E.JP"} {
		org, err := svc.FindByEmailDomain(context.Background(), domain)
		if err != nil || org == nil || org.ID != 3 {
			t.Fatalf("%q: org=%v err=%v, want 学園3", domain, org, err)
		}
	}
	if org, err := svc.FindByEmailDomain(context.Background(), "a..b.jp"); err != nil || org != nil {
		t.Fatalf("不正なドメイン: org=%v err=%v, want nil", org, err)
	}
}
