package repository

import (
	"context"

	"Backend/internal/models"
)

// SchoolRepository は個別校・担当管理者・企業掲載承認リストの永続化インターフェース。
type SchoolRepository interface {
	Create(school *models.School) error
	Update(school *models.School) error
	FindByID(id uint) (*models.School, error)
	FindByName(name string, organizationID uint) (*models.School, error)
	// List は organizationID が nil なら全学園を返す。
	List(organizationID *uint, limit, offset int) ([]models.School, int64, error)
	// SAMLStatuses は学校ID → SAML の状態（school_saml_configs.status）。設定の無い学校は含まない。
	// 一覧に状態を付けるのに使う。1回のクエリで取り、学校ごとに引かない（N+1 にしない）。
	SAMLStatuses(ctx context.Context, schoolIDs []uint) (map[uint]string, error)

	AddMember(m *models.AdminSchoolMembership) error
	RemoveMember(userID, schoolID uint) error
	ListSchoolsForAdmin(userID uint) ([]models.School, error)

	AddCompanyApproval(a *models.SchoolCompanyApproval) error
	RemoveCompanyApproval(schoolID, companyID uint) error
	IsCompanyApproved(schoolID, companyID uint) (bool, error)
	ListApprovedCompanyIDs(schoolID uint) ([]uint, error)
}

// SchoolSAMLConfigRepository は学校ごとの SAML ログインの設定を扱う（SOCAIAGENT-858）。
type SchoolSAMLConfigRepository interface {
	// FindBySchoolID は設定が無ければ nil, nil を返す。
	FindBySchoolID(ctx context.Context, schoolID uint) (*models.SchoolSAMLConfig, error)
	// Save は学校の設定を作るか上書きする。
	Save(ctx context.Context, cfg *models.SchoolSAMLConfig) error
	// ListEnabled はログインに使える（status=enabled）設定を返す。メールのドメインから学校を探すのに使う。
	ListEnabled(ctx context.Context) ([]models.SchoolSAMLConfig, error)
}
