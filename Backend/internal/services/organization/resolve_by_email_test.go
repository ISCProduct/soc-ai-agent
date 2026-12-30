package organization

import (
	"context"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-988・989: メールアドレスのドメインから学園と学校を引く。無効な学園・学校は一致とみなさない。
func TestOrganizationService_ResolveByEmail(t *testing.T) {
	svc, repo := newEmailDomainService()
	repo.orgs[3] = &models.Organization{ID: 3, Name: "学園C", Slug: "c", Status: models.OrgStatusDisabled, EmailDomains: "c.example.ac.jp"}
	// 学園A: A1 だけのドメイン・A1 と A2 で共有するドメイン・無効な学校 A3 のドメイン（学園Aのドメインにも持つ）
	repo.orgs[1].EmailDomains = "a.example.ac.jp,a3.example.ac.jp"
	repo.schools[11].EmailDomains = "a1.example.ac.jp,shared.example.ac.jp"
	repo.schools[12].EmailDomains = "shared.example.ac.jp"
	repo.schools[13] = &models.School{ID: 13, OrganizationID: 1, Name: "A3校", Status: models.SchoolStatusDisabled, EmailDomains: "a3.example.ac.jp"}
	repo.schools[31] = &models.School{ID: 31, OrganizationID: 3, Name: "C1校", Status: models.SchoolStatusActive, EmailDomains: "c1.example.ac.jp"}

	tests := []struct {
		name         string
		email        string
		wantOrgID    uint
		wantSchoolID uint
	}{
		{"学園のドメインは学園だけ", "s1@b.example.ac.jp", 2, 0},
		{"大文字でも一致", "S1@B.Example.AC.JP", 2, 0},
		{"学校のドメインに1校だけ一致したら学校と学園", "s1@a1.example.ac.jp", 1, 11},
		{"複数校に一致したら学園だけ", "s1@shared.example.ac.jp", 1, 0},
		{"無効な学校は一致しないので学園のドメインで学園だけ", "s1@a3.example.ac.jp", 1, 0},
		{"別の学園の学校", "s1@b1.example.ac.jp", 2, 21},
		{"無効な学園の学校は一致しない", "s1@c1.example.ac.jp", 0, 0},
		{"サブドメインは別のドメイン", "s1@x.a1.example.ac.jp", 0, 0},
		{"無効な学園", "s1@c.example.ac.jp", 0, 0},
		{"どれにも一致しない", "s1@gmail.com", 0, 0},
		{"@が無い", "no-at-mark", 0, 0},
		{"空", "", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			org, school, err := svc.ResolveByEmail(context.Background(), tt.email)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var gotOrg, gotSchool uint
			if org != nil {
				gotOrg = org.ID
			}
			if school != nil {
				gotSchool = school.ID
			}
			if gotOrg != tt.wantOrgID || gotSchool != tt.wantSchoolID {
				t.Fatalf("org=%d school=%d, want org=%d school=%d", gotOrg, gotSchool, tt.wantOrgID, tt.wantSchoolID)
			}
		})
	}
}

// J6: 学園自身にドメインが無くても、配下の有効な学校にドメインがあれば「ドメインを設定した学園」として扱う。
func TestOrganizationService_HostHasEmailDomains(t *testing.T) {
	svc, repo := newEmailDomainService()
	ctx := context.Background()
	repo.orgs[1].EmailDomains = ""
	repo.schools[11].EmailDomains = ""
	repo.schools[12].EmailDomains = ""
	for id, sc := range repo.schools {
		sc.EmailDomains = ""
		repo.schools[id] = sc
	}
	org := repo.orgs[1]

	if got, _ := svc.HostHasEmailDomains(ctx, org); got {
		t.Fatal("どこにもドメインが無いのに true")
	}
	repo.schools[11].EmailDomains = "a1.example.ac.jp"
	if got, _ := svc.HostHasEmailDomains(ctx, org); !got {
		t.Error("学校にだけドメインがあるのに false")
	}
	repo.schools[11].Status = models.SchoolStatusDisabled
	if got, _ := svc.HostHasEmailDomains(ctx, org); got {
		t.Error("無効な学校のドメインは数えない")
	}
	repo.schools[11].Status = models.SchoolStatusActive
	repo.schools[11].OrganizationID = 2
	if got, _ := svc.HostHasEmailDomains(ctx, org); got {
		t.Error("別の学園の学校のドメインは数えない")
	}
	repo.orgs[1].EmailDomains = "a.example.ac.jp"
	if got, _ := svc.HostHasEmailDomains(ctx, org); !got {
		t.Error("学園のドメインがあるのに false")
	}
}
