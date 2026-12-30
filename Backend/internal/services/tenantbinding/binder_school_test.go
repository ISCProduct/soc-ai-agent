package tenantbinding_test

import (
	"context"
	"testing"

	"Backend/internal/models"
	"Backend/internal/services/tenantbinding"
	"Backend/internal/services/tenantbinding/bindingtest"
)

// SOCAIAGENT-989: 学校のドメインに1校だけ一致したら、その学校と学園に結び付ける（J1）。決まらなければ学園だけ（J2）。

const (
	schoolA2 uint = 102
	schoolA3 uint = 103
)

// 学園Aに学校 A1（a1 のドメインと共有ドメイン）・A2（a2 のドメインと共有ドメイン）・A3（無効・a3 のドメイン）を足す。
func newSchoolDomainBinder() (*tenantbinding.Binder, *bindingtest.OrgRepo) {
	binder, repo := bindingtest.New()
	repo.Schools.Schools[0].EmailDomains = "a1.example.ac.jp,shared.example.ac.jp"
	repo.Schools.Schools = append(repo.Schools.Schools,
		models.School{ID: schoolA2, OrganizationID: bindingtest.OrgA, Name: "A2校", Status: models.SchoolStatusActive, EmailDomains: "a2.example.ac.jp,shared.example.ac.jp"},
		models.School{ID: schoolA3, OrganizationID: bindingtest.OrgA, Name: "A3校", Status: models.SchoolStatusDisabled, EmailDomains: "a3.example.ac.jp"},
	)
	return binder, repo
}

func TestBinder_ForNew_School(t *testing.T) {
	tests := []struct {
		name         string
		email        string
		verified     bool
		wantOrgID    uint
		wantSchoolID uint
	}{
		{"学校のドメインに1校だけ一致したら学園と学校", "s@a1.example.ac.jp", true, bindingtest.OrgA, bindingtest.SchoolA},
		{"別の学校のドメイン", "s@a2.example.ac.jp", true, bindingtest.OrgA, schoolA2},
		{"複数校に一致したら学園だけ", "s@shared.example.ac.jp", true, bindingtest.OrgA, 0},
		{"学園のドメインは学園だけ", "s@a.example.ac.jp", true, bindingtest.OrgA, 0},
		{"無効な学校は一致しない", "s@a3.example.ac.jp", true, 0, 0},
		{"メール未確認は結び付けない", "s@a1.example.ac.jp", false, 0, 0},
		{"どこにも一致しない", "s@gmail.com", true, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binder, _ := newSchoolDomainBinder()
			d, err := binder.ForNew(context.Background(), tt.email, tt.verified, false, 0)
			if err != nil {
				t.Fatal(err)
			}
			var gotSchool uint
			if d.SchoolID != nil {
				gotSchool = *d.SchoolID
			}
			if d.OrgID != tt.wantOrgID || gotSchool != tt.wantSchoolID {
				t.Fatalf("org=%d school=%d, want org=%d school=%d", d.OrgID, gotSchool, tt.wantOrgID, tt.wantSchoolID)
			}
		})
	}
}

func TestBinder_ForExisting_MoveSchool(t *testing.T) {
	a1ID, a2ID := bindingtest.SchoolA, schoolA2
	tests := []struct {
		name       string
		user       models.User
		wantSchool *uint
	}{
		{
			name:       "ドメインで決まった学校へ移す",
			user:       models.User{ID: 1, Email: "s@a2.example.ac.jp"},
			wantSchool: &a2ID,
		},
		{
			name:       "ドメインで決まった学校が従来の学校名より優先",
			user:       models.User{ID: 2, Email: "s@a2.example.ac.jp", SchoolName: "A1校"},
			wantSchool: &a2ID,
		},
		{
			name:       "学園のドメインだけなら従来の学校名で解決",
			user:       models.User{ID: 3, Email: "s@a.example.ac.jp", SchoolName: "A1校"},
			wantSchool: &a1ID,
		},
		{
			name:       "複数校に一致したら学校名も無ければ未設定",
			user:       models.User{ID: 4, Email: "s@shared.example.ac.jp"},
			wantSchool: nil,
		},
		{
			name:       "移し先の学園の学校をすでに持っていれば上書きしない",
			user:       models.User{ID: 5, Email: "s@a2.example.ac.jp", SchoolID: &a1ID},
			wantSchool: &a1ID,
		},
		{
			name:       "別の学園の学校（既定組織の学校など）は持ち越さない",
			user:       models.User{ID: 6, Email: "s@a2.example.ac.jp", SchoolID: ptrUint(999)},
			wantSchool: &a2ID,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binder, repo := newSchoolDomainBinder()
			tt.user.OrganizationID = models.DefaultOrganizationID
			if err := binder.ForExisting(context.Background(), &tt.user, true, 0); err != nil && !tenantbinding.IsHandoff(err) {
				t.Fatal(err)
			}
			if len(repo.Moves) != 1 {
				t.Fatalf("moves = %+v, want 1", repo.Moves)
			}
			got := repo.Moves[0].SchoolID
			if (got == nil) != (tt.wantSchool == nil) || (got != nil && *got != *tt.wantSchool) {
				t.Fatalf("school = %v, want %v", got, tt.wantSchool)
			}
			if tt.user.SchoolID != got && (tt.user.SchoolID == nil || got == nil || *tt.user.SchoolID != *got) {
				t.Fatalf("user.SchoolID = %v, want %v", tt.user.SchoolID, got)
			}
		})
	}
}

func TestBinder_BindDefaultUsers_School(t *testing.T) {
	binder, repo := newSchoolDomainBinder()
	repo.DefaultUsers = []models.User{{ID: 1, Email: "s@a2.example.ac.jp", OrganizationID: models.DefaultOrganizationID}}
	if _, err := binder.BindDefaultUsers(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if len(repo.Moves) != 1 || repo.Moves[0].SchoolID == nil || *repo.Moves[0].SchoolID != schoolA2 {
		t.Fatalf("moves = %+v, want 学校 A2", repo.Moves)
	}
}

func ptrUint(v uint) *uint { return &v }
