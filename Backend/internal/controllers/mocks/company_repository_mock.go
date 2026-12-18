package mocks

import (
	"Backend/internal/models"
	"context"
	"time"

	"github.com/stretchr/testify/mock"
)

// CompanyRepositoryMock CompanyRepositoryのモック実装
type CompanyRepositoryMock struct {
	mock.Mock
}

func (m *CompanyRepositoryMock) FindAllActive(limit, offset int) ([]models.Company, error) {
	args := m.Called(limit, offset)
	if v := args.Get(0); v != nil {
		return v.([]models.Company), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) FindAllActiveNames(q string, limit int) ([]models.CompanyName, error) {
	args := m.Called(q, limit)
	if v := args.Get(0); v != nil {
		return v.([]models.CompanyName), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) ListActiveFiltered(limit, offset int, name, status, industry, readiness, orderBy string, schoolID *uint) ([]models.Company, int64, error) {
	args := m.Called(limit, offset, name, status, industry, readiness, orderBy, schoolID)
	if v := args.Get(0); v != nil {
		return v.([]models.Company), args.Get(1).(int64), args.Error(2)
	}
	return nil, args.Get(1).(int64), args.Error(2)
}

func (m *CompanyRepositoryMock) ListActiveIndustries() ([]string, error) {
	args := m.Called()
	if v := args.Get(0); v != nil {
		return v.([]string), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) FindAllPublished(limit, offset int) ([]models.Company, error) {
	args := m.Called(limit, offset)
	if v := args.Get(0); v != nil {
		return v.([]models.Company), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) CountPublished() (int64, error) {
	args := m.Called()
	return args.Get(0).(int64), args.Error(1)
}

func (m *CompanyRepositoryMock) FindByID(id uint) (*models.Company, error) {
	args := m.Called(id)
	if v := args.Get(0); v != nil {
		return v.(*models.Company), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) FindByIDs(ids []uint) ([]models.Company, error) {
	args := m.Called(ids)
	if v := args.Get(0); v != nil {
		return v.([]models.Company), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) FindByName(name string) (*models.Company, error) {
	args := m.Called(name)
	if v := args.Get(0); v != nil {
		return v.(*models.Company), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) FindByCorporateNumber(corporateNumber string) (*models.Company, error) {
	args := m.Called(corporateNumber)
	if v := args.Get(0); v != nil {
		return v.(*models.Company), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) GetWeightProfile(companyID uint, jobPositionID *uint) (*models.CompanyWeightProfile, error) {
	args := m.Called(companyID, jobPositionID)
	if v := args.Get(0); v != nil {
		return v.(*models.CompanyWeightProfile), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) GetWeightProfilesByCompanyIDs(companyIDs []uint) (map[uint]*models.CompanyWeightProfile, error) {
	args := m.Called(companyIDs)
	if v := args.Get(0); v != nil {
		return v.(map[uint]*models.CompanyWeightProfile), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) Create(company *models.Company) error {
	args := m.Called(company)
	return args.Error(0)
}

func (m *CompanyRepositoryMock) Update(company *models.Company) error {
	args := m.Called(company)
	return args.Error(0)
}

func (m *CompanyRepositoryMock) SaveFetchedInfo(ctx context.Context, company *models.Company, fields []string) error {
	args := m.Called(ctx, company, fields)
	return args.Error(0)
}

func (m *CompanyRepositoryMock) FindJobPositionByCompanyAndTitle(companyID uint, title string) (*models.CompanyJobPosition, error) {
	args := m.Called(companyID, title)
	if v := args.Get(0); v != nil {
		return v.(*models.CompanyJobPosition), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) FindJobPositionByID(id uint) (*models.CompanyJobPosition, error) {
	args := m.Called(id)
	if v := args.Get(0); v != nil {
		return v.(*models.CompanyJobPosition), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) CreateJobPosition(position *models.CompanyJobPosition) error {
	args := m.Called(position)
	return args.Error(0)
}

func (m *CompanyRepositoryMock) UpdateJobPosition(position *models.CompanyJobPosition) error {
	args := m.Called(position)
	return args.Error(0)
}

func (m *CompanyRepositoryMock) FindJobPositionsByCompany(companyID uint) ([]models.CompanyJobPosition, error) {
	args := m.Called(companyID)
	if v := args.Get(0); v != nil {
		return v.([]models.CompanyJobPosition), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) ListJobPositions(companyID, schoolID *uint, limit int) ([]models.CompanyJobPosition, error) {
	args := m.Called(companyID, schoolID, limit)
	if v := args.Get(0); v != nil {
		return v.([]models.CompanyJobPosition), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) ListJobPositionsPage(ctx context.Context, companyID, schoolID *uint, limit, offset int) ([]models.CompanyJobPosition, error) {
	args := m.Called(ctx, companyID, schoolID, limit, offset)
	if v := args.Get(0); v != nil {
		return v.([]models.CompanyJobPosition), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) CreateOrUpdateWeightProfile(profile *models.CompanyWeightProfile) error {
	args := m.Called(profile)
	return args.Error(0)
}

func (m *CompanyRepositoryMock) CountWeightProfiles() (int64, error) {
	args := m.Called()
	return args.Get(0).(int64), args.Error(1)
}

func (m *CompanyRepositoryMock) CountPublishedWithoutWeightProfile() (int64, error) {
	args := m.Called()
	return args.Get(0).(int64), args.Error(1)
}

func (m *CompanyRepositoryMock) ListPublishedL1WarmCandidates(limit int, infoTTL time.Duration) ([]models.CompanyL1WarmRow, error) {
	args := m.Called(limit, infoTTL)
	if v := args.Get(0); v != nil {
		return v.([]models.CompanyL1WarmRow), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) CountL1Coverage(infoTTL time.Duration) (*models.L1CoverageStats, error) {
	args := m.Called(infoTTL)
	if v := args.Get(0); v != nil {
		return v.(*models.L1CoverageStats), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) ListActiveMissingFetchCandidates(limit int, primaryOnly bool) ([]models.Company, error) {
	args := m.Called(limit, primaryOnly)
	if v := args.Get(0); v != nil {
		return v.([]models.Company), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *CompanyRepositoryMock) FillCorporateNumberIfEmpty(ctx context.Context, id uint, corporateNumber string) (bool, error) {
	args := m.Called(ctx, id, corporateNumber)
	return args.Bool(0), args.Error(1)
}

func (m *CompanyRepositoryMock) SaveRegistryCheck(ctx context.Context, id uint, corporateNumber, status, kind string, closedOn, checkedAt *time.Time) (bool, error) {
	args := m.Called(ctx, id, corporateNumber, status, kind, closedOn, checkedAt)
	return args.Bool(0), args.Error(1)
}

func (m *CompanyRepositoryMock) ResetRegistryStatus(ctx context.Context, id uint) error {
	return m.Called(ctx, id).Error(0)
}
