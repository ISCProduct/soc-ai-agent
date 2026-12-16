package repository

import (
	"context"
	"errors"

	"Backend/internal/models"
)

// ErrOrganizationNotFound は WithOrganizationLock で学園の行が見つからないとき。
var ErrOrganizationNotFound = errors.New("学園が見つかりません")

// SchoolRepository は個別校・担当管理者・企業掲載承認リストの永続化インターフェース。
type SchoolRepository interface {
	Create(school *models.School) error
	Update(school *models.School) error
	FindByID(id uint) (*models.School, error)
	FindByName(name string, organizationID uint) (*models.School, error)
	// List は organizationID が nil なら全学園を返す。
	List(organizationID *uint, limit, offset int) ([]models.School, int64, error)
	// WithOrganizationLock は organizations の該当行を SELECT ... FOR UPDATE でロックした
	// 1つのトランザクションで fn を実行する。fn に渡す tx はそのトランザクションの中で動く。
	// 同じ学園への学校の登録・名前変更を直列にし、確認と書き込みの間に割り込ませないために使う。
	// 学園が無ければ ErrOrganizationNotFound。fn がエラーを返せばロールバックする。
	WithOrganizationLock(ctx context.Context, organizationID uint, fn func(tx SchoolRepository) error) error
	// ListNamesByOrganization は学園の全校の id と name だけを返す（件数で打ち切らない）。
	ListNamesByOrganization(ctx context.Context, organizationID uint) ([]models.School, error)

	AddMember(m *models.AdminSchoolMembership) error
	RemoveMember(userID, schoolID uint) error
	ListSchoolsForAdmin(userID uint) ([]models.School, error)

	AddCompanyApproval(a *models.SchoolCompanyApproval) error
	RemoveCompanyApproval(schoolID, companyID uint) error
	IsCompanyApproved(schoolID, companyID uint) (bool, error)
	ListApprovedCompanyIDs(schoolID uint) ([]uint, error)
}
