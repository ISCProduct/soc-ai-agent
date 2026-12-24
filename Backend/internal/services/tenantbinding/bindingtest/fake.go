// Package bindingtest は、学園の判別（tenantbinding）を通す経路のテスト用の部品。
// 判定（Decide）と OrganizationService は本物を使い、学園の保存先だけをメモリに置く。
package bindingtest

import (
	"context"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/organization"
	"Backend/internal/services/tenantbinding"
)

// Move は MoveUserFromDefault の呼び出しの記録。
type Move struct {
	UserID, OrgID uint
	SchoolID      *uint
}

// OrgRepo はメモリ上の学園。使うメソッドだけを実装する。
type OrgRepo struct {
	repository.OrganizationRepository
	Orgs  map[uint]*models.Organization
	Moves []Move
	// DefaultUsers は ListBindableDefaultUsers が返す利用者（一括の移し替えの候補）。
	DefaultUsers []models.User
	// Related は利用者ごとの、移し替えで付け替える行の件数（表ごと）。
	Related map[uint]map[string]int64
	// Schools は同じ Binder が使う学校（担当校を足すのに使う）。
	Schools *SchoolRepo
}

func (r *OrgRepo) ListBindableDefaultUsers(context.Context) ([]models.User, error) {
	return r.DefaultUsers, nil
}

func (r *OrgRepo) CountUserScopedRows(_ context.Context, userID uint) (map[string]int64, error) {
	return r.Related[userID], nil
}

func (r *OrgRepo) FindByID(id uint) (*models.Organization, error) {
	o, ok := r.Orgs[id]
	if !ok {
		return nil, nil
	}
	cp := *o
	return &cp, nil
}

func (r *OrgRepo) ListWithEmailDomains(context.Context) ([]models.Organization, error) {
	var out []models.Organization
	for _, o := range r.Orgs {
		if o.EmailDomains != "" {
			out = append(out, *o)
		}
	}
	return out, nil
}

// ListSchoolsWithEmailDomains は Schools（学校）のうちドメインを設定した学校を返す。
func (r *OrgRepo) ListSchoolsWithEmailDomains(context.Context) ([]models.School, error) {
	var out []models.School
	if r.Schools == nil {
		return out, nil
	}
	for _, sc := range r.Schools.Schools {
		if sc.EmailDomains != "" {
			out = append(out, sc)
		}
	}
	return out, nil
}

func (r *OrgRepo) MoveUserFromDefault(_ context.Context, userID, orgID uint, schoolID *uint) (bool, error) {
	r.Moves = append(r.Moves, Move{UserID: userID, OrgID: orgID, SchoolID: schoolID})
	return true, nil
}

// SchoolRepo は学校名で学園の学校を引く。
type SchoolRepo struct {
	repository.SchoolRepository
	Schools []models.School
	// AdminSchools は管理者・職員の担当校（user_id → 学校）。
	AdminSchools map[uint][]models.School
}

func (r *SchoolRepo) ListSchoolsForAdmin(userID uint) ([]models.School, error) {
	return r.AdminSchools[userID], nil
}

func (r *SchoolRepo) FindByID(id uint) (*models.School, error) {
	for i := range r.Schools {
		if r.Schools[i].ID == id {
			return &r.Schools[i], nil
		}
	}
	return nil, nil
}

func (r *SchoolRepo) FindByName(name string, orgID uint) (*models.School, error) {
	for i := range r.Schools {
		if r.Schools[i].Name == name && r.Schools[i].OrganizationID == orgID {
			return &r.Schools[i], nil
		}
	}
	return nil, nil
}

// 学園の例。A（slug a, ドメイン a.example.ac.jp, 学校 A1（ドメイン a1.example.ac.jp））・B（slug b, ドメイン b.example.ac.jp）・
// C（slug c, ドメインなし）。
const (
	OrgA    uint = 10
	OrgB    uint = 20
	OrgC    uint = 30
	SchoolA uint = 101
)

// New は学園 A・B・C を入れた Binder と、その保存先を返す。
func New() (*tenantbinding.Binder, *OrgRepo) {
	repo := &OrgRepo{Orgs: map[uint]*models.Organization{
		models.DefaultOrganizationID: {ID: models.DefaultOrganizationID, Slug: models.DefaultOrganizationSlug, Status: models.OrgStatusActive},
		OrgA:                         {ID: OrgA, Slug: "a", Status: models.OrgStatusActive, EmailDomains: "a.example.ac.jp"},
		OrgB:                         {ID: OrgB, Slug: "b", Status: models.OrgStatusActive, EmailDomains: "b.example.ac.jp"},
		OrgC:                         {ID: OrgC, Slug: "c", Status: models.OrgStatusActive},
	}}
	schools := &SchoolRepo{Schools: []models.School{{ID: SchoolA, OrganizationID: OrgA, Name: "A1校", Status: models.SchoolStatusActive, EmailDomains: "a1.example.ac.jp"}},
		AdminSchools: map[uint][]models.School{}}
	repo.Schools = schools
	return tenantbinding.NewBinder(organization.NewOrganizationService(repo), schools), repo
}
