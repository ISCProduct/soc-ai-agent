package organization

import (
	"context"
	"errors"
	"slices"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-989: 学校のメールのドメイン・契約の保存。

// 1つのドメインは1つの学園にだけ属する。別の学園の学園・学校と重なれば 409、同じ学園の中なら保存できる。
func TestOrganizationService_UpdateSchool_DomainConflicts(t *testing.T) {
	tests := []struct {
		name     string
		schoolID uint
		domains  []string
		wantErr  error
	}{
		{"別の学園の学園のドメインは 409", 11, []string{"b.example.ac.jp"}, ErrEmailDomainTaken},
		{"別の学園の学校のドメインは 409", 11, []string{"B1.example.ac.jp"}, ErrEmailDomainTaken},
		{"自分の学園のドメインは保存できる", 12, []string{"a.example.ac.jp"}, nil},
		{"同じ学園の別の学校のドメインは保存できる", 12, []string{"a1.example.ac.jp"}, nil},
		{"どこにも無いドメイン", 12, []string{"a2.example.ac.jp"}, nil},
		{"形が正しくなければ 400", 12, []string{"a@example.ac.jp"}, ErrInvalidEmailDomain},
		{"空の配列で消せる", 21, []string{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newEmailDomainService()
			repo.orgs[1].EmailDomains = "a.example.ac.jp"
			repo.schools[11].EmailDomains = "a1.example.ac.jp"
			before := repo.schools[tt.schoolID].EmailDomains
			school, err := svc.UpdateSchool(context.Background(), tt.schoolID, UpdateSchoolInput{EmailDomains: &tt.domains})
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if repo.schools[tt.schoolID].EmailDomains != before {
					t.Fatalf("拒否したのに保存された: %+v", repo.schools[tt.schoolID])
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := slices.Compact(slices.Clone(tt.domains))
			for i := range want {
				want[i] = models.SplitEmailDomains(want[i])[0]
			}
			if !slices.Equal(school.EmailDomainList(), want) || !slices.Equal(repo.schools[tt.schoolID].EmailDomainList(), want) {
				t.Fatalf("email_domains = %q, want %v", repo.schools[tt.schoolID].EmailDomains, want)
			}
		})
	}
}

// 学園の保存の側でも、自分の学園のドメインが別の学園の学校と重なれば 409。
func TestOrganizationService_UpdateOrganization_ConflictsWithOtherOrgSchool(t *testing.T) {
	svc, repo := newEmailDomainService()
	_, err := svc.Update(context.Background(), 1, UpdateOrganizationInput{EmailDomains: ptr([]string{"b1.example.ac.jp"})})
	if !errors.Is(err, ErrEmailDomainTaken) {
		t.Fatalf("err = %v, want ErrEmailDomainTaken", err)
	}
	if repo.orgs[1].EmailDomains != "" {
		t.Fatalf("拒否したのに保存された: %+v", repo.orgs[1])
	}
	// 自分の学園の学校と重なるのは構わない
	repo.schools[11].EmailDomains = "a1.example.ac.jp"
	if _, err := svc.Update(context.Background(), 1, UpdateOrganizationInput{EmailDomains: ptr([]string{"a1.example.ac.jp"})}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOrganizationService_UpdateSchool_Contract(t *testing.T) {
	str := ptr[string]
	tests := []struct {
		name      string
		before    models.School
		input     UpdateSchoolInput
		wantErr   error
		wantPlan  *string
		wantStart string
		wantEnd   string
	}{
		{
			name:     "プランと期間を設定する",
			input:    UpdateSchoolInput{Plan: str("standard"), ContractStartDate: str("2027-04-01"), ContractEndDate: str("2028-03-31")},
			wantPlan: str("standard"), wantStart: "2027-04-01", wantEnd: "2028-03-31",
		},
		{
			name:     "プランの空文字で学園を引き継ぐ状態に戻す",
			before:   models.School{Plan: str("pro")},
			input:    UpdateSchoolInput{Plan: str(" ")},
			wantPlan: nil,
		},
		{
			name:     "渡さない項目は変えない",
			before:   models.School{Plan: str("pro")},
			input:    UpdateSchoolInput{ContractEndDate: str("2028-03-31")},
			wantPlan: str("pro"), wantEnd: "2028-03-31",
		},
		{name: "不正なプランは 400", input: UpdateSchoolInput{Plan: str("enterprise")}, wantErr: ErrInvalidOrgPlan},
		{name: "日付の形が不正は 400", input: UpdateSchoolInput{ContractEndDate: str("2028/03/31")}, wantErr: ErrInvalidContractDate},
		{
			name:    "終了日が開始日より前は 400",
			input:   UpdateSchoolInput{ContractStartDate: str("2028-04-01"), ContractEndDate: str("2028-03-31")},
			wantErr: ErrContractDateRange,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newEmailDomainService()
			tt.before.ID, tt.before.OrganizationID, tt.before.Name = 12, 1, "A2校"
			repo.schools[12] = &tt.before
			got, err := svc.UpdateSchool(context.Background(), 12, tt.input)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if (got.Plan == nil) != (tt.wantPlan == nil) || (got.Plan != nil && *got.Plan != *tt.wantPlan) {
				t.Fatalf("plan = %v, want %v", got.Plan, tt.wantPlan)
			}
			fmtDate := func(d interface{ Format(string) string }) string { return d.Format("2006-01-02") }
			if tt.wantStart != "" && (got.ContractStartDate == nil || fmtDate(got.ContractStartDate) != tt.wantStart) {
				t.Fatalf("start = %v, want %s", got.ContractStartDate, tt.wantStart)
			}
			if tt.wantEnd != "" && (got.ContractEndDate == nil || fmtDate(got.ContractEndDate) != tt.wantEnd) {
				t.Fatalf("end = %v, want %s", got.ContractEndDate, tt.wantEnd)
			}
		})
	}
}

func TestOrganizationService_UpdateSchool_NotFound(t *testing.T) {
	svc, _ := newEmailDomainService()
	if _, err := svc.UpdateSchool(context.Background(), 999, UpdateSchoolInput{Plan: ptr("pro")}); !errors.Is(err, ErrSchoolNotFound) {
		t.Fatalf("err = %v, want ErrSchoolNotFound", err)
	}
}
