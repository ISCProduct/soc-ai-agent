package admin

import (
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/scraper"

	"github.com/stretchr/testify/mock"
)

// syncRelationRepo は資本関係の保存を記録する。protectedChild の子は、出典のある行に守られて書かなかったものとして false を返す。
type syncRelationRepo struct {
	capitalRatioless
	protectedChild map[uint]bool
}

func (r *syncRelationRepo) UpsertCapitalRelation(_, childID uint, _ string, _ *float64, _ string) (bool, error) {
	return !r.protectedChild[childID], nil
}

// capitalRatioless は使わないメソッドを満たす。
type capitalRatioless struct{}

func (capitalRatioless) UpsertBusinessRelation(uint, uint, string, string) error { return nil }
func (capitalRatioless) GetRelationsByCompanyID(uint) ([]models.CompanyRelation, error) {
	return nil, nil
}
func (capitalRatioless) GetRelationsByCompanyIDs([]uint) ([]models.CompanyRelation, error) {
	return nil, nil
}
func (capitalRatioless) GetMarketInfoByCompanyID(uint) (*models.CompanyMarketInfo, error) {
	return nil, nil
}
func (capitalRatioless) GetMarketInfoByCompanyIDs([]uint) (map[uint]*models.CompanyMarketInfo, error) {
	return nil, nil
}
func (capitalRatioless) UpsertMarketInfo(*models.CompanyMarketInfo) error { return nil }

// 守られて書かなかった資本関係は、クロールの関係の同期件数に数えない（SOCAIAGENT-1001）。社名は架空。
func TestSyncRelationsFromNodes_CountsOnlyWritten(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByCorporateNumber", "9000000000001").Return(&models.Company{ID: 1, Name: "架空本体株式会社"}, nil)
	repo.On("FindByName", "架空関連A株式会社").Return(&models.Company{ID: 2, Name: "架空関連A株式会社"}, nil)
	repo.On("FindByName", "架空関連B株式会社").Return(&models.Company{ID: 3, Name: "架空関連B株式会社"}, nil)
	repo.On("FindByName", mock.Anything).Return(nil, nil)
	c := &AdminCompanyGraphController{companyRepo: repo, relationRepo: &syncRelationRepo{protectedChild: map[uint]bool{3: true}}}

	got := c.syncRelationsFromNodes(map[string]*scraper.CompanyNode{
		"x": {CorporateNumber: "9000000000001", RelatedCompaniesText: "架空関連A株式会社、架空関連B株式会社"},
	})
	if got != 1 {
		t.Errorf("同期件数 = %d, want 1（守られた組は数えない）", got)
	}
}
