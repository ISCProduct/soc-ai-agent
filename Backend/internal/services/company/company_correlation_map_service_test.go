package company_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/services/company"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestDeriveShortBusiness_PrefersMainBusinessFirstSentence(t *testing.T) {
	text, src, known := company.DeriveShortBusiness(
		"企業向けのクラウド環境を設計・構築する。長期運用も支援する。",
		"長い説明文",
	)
	assert.True(t, known)
	assert.Equal(t, "main_business", src)
	assert.Equal(t, "企業向けのクラウド環境を設計・構築する", text)
}

func TestDeriveShortBusiness_EmptyWhenMissing(t *testing.T) {
	text, src, known := company.DeriveShortBusiness("  ", "")
	assert.False(t, known)
	assert.Equal(t, "", text)
	assert.Equal(t, "", src)
}

func TestCompanyCorrelationMapService_Build_DistinguishesSubsidiaryAndAffiliate(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&models.Company{
		ID: 1, IsActive: true, CorporateNumber: "1234567890123", Name: "起点", NameReading: "きてん", MainBusiness: "業務システムを企画・開発する。",
	}, nil)
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 1, IsActive: true, CorporateNumber: "1234567890123", Name: "起点", NameReading: "きてん", MainBusiness: "業務システムを企画・開発する。"},
		{ID: 2, IsActive: true, Name: "子会社A", NameReading: "あ"},
		{ID: 3, IsActive: true, Name: "関連会社B", NameReading: "い"},
		{ID: 4, IsActive: true, Name: "親会社", NameReading: "おや"},
	}, nil)

	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{
		1: {CompanyID: 1, MarketType: "prime", IsListed: true},
	}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{
		capitalRel(4, 1, "capital_subsidiary"),
		capitalRel(1, 2, "capital_subsidiary"),
		capitalRel(1, 3, "capital_affiliate"),
		businessRel(1, 2, "business_partner", "在庫管理システムを提供"),
	}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	got, err := svc.Build(context.Background(), 1)
	require.NoError(t, err)

	assert.Equal(t, uint(1), got.FocusCompanyID)
	require.Len(t, got.CapitalEdges, 3)

	types := map[string]int{}
	for _, e := range got.CapitalEdges {
		types[e.RelationType]++
		assert.NotEmpty(t, e.RelationLabel)
	}
	assert.Equal(t, 2, types["capital_subsidiary"])
	assert.Equal(t, 1, types["capital_affiliate"])

	require.Len(t, got.BusinessEdges, 1)
	assert.Equal(t, uint(1), got.BusinessEdges[0].FromID)
	assert.Equal(t, uint(2), got.BusinessEdges[0].ToID)
	assert.True(t, got.BusinessEdges[0].DescriptionKnown)
	assert.Contains(t, got.BusinessEdges[0].Description, "在庫管理")

	assert.Equal(t, []uint{4}, got.Meta.DirectParentIDs)
	assert.Equal(t, []uint{2, 3}, got.Meta.DirectChildIDs) // あ, い
	assert.Equal(t, 2, got.Meta.DirectChildTotal)

	var focus company.CorrelationMapNode
	for _, n := range got.Nodes {
		if n.IsFocus {
			focus = n
		}
	}
	assert.True(t, focus.ShortBusinessKnown)
	assert.True(t, focus.MarketTypeKnown)
	assert.Equal(t, "prime", focus.MarketType)
	assert.Equal(t, "unavailable", focus.BusinessTagsStatus)
	assert.Empty(t, focus.BusinessTags)
}

func TestCompanyCorrelationMapService_Build_InitialChildLimit(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, IsActive: true, Name: "親"}, nil)

	children := make([]models.Company, 0, 6)
	rels := make([]models.CompanyRelation, 0, 6)
	for i := 2; i <= 7; i++ {
		children = append(children, models.Company{
			ID: uint(i), IsActive: true, Name: string(rune('A' + i - 2)), NameReading: string(rune('a' + i - 2)),
		})
		rels = append(rels, capitalRel(1, uint(i), "capital_subsidiary"))
	}
	all := append([]models.Company{{ID: 1, IsActive: true, Name: "親"}}, children...)
	companyRepo.On("FindByIDs", mock.Anything).Return(all, nil)

	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return(rels, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	got, err := svc.Build(context.Background(), 1)
	require.NoError(t, err)

	assert.Equal(t, 6, got.Meta.DirectChildTotal)
	assert.Equal(t, company.CorrelationMapInitialChildLimit, len(got.Meta.InitialChildIDs))
	assert.Equal(t, 2, got.Meta.RemainingChildCount)
	assert.Equal(t, got.Meta.DirectChildIDs[:4], got.Meta.InitialChildIDs)
}

func TestCompanyCorrelationMapService_CompareBusiness(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 1, IsActive: true, CorporateNumber: "1234567890123", Name: "A", MainBusiness: "業務システム全体を企画・開発する。"},
		{ID: 2, IsActive: true, CorporateNumber: "1234567890123", Name: "B", MainBusiness: "システムを動かすクラウド環境を構築する。"},
	}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, &relationRepoMock{})
	got, err := svc.CompareBusiness(1, 2)
	require.NoError(t, err)
	assert.Equal(t, false, got["compare_text_available"])
	focus := got["focus"].(map[string]any)
	assert.Contains(t, focus["short_business"], "業務システム")
}

// 再取得で parent/child が逆転した鏡像行が残っていても、学生向けAPIは
// 同じ2社を「親かつ子」にしない。
func TestCompanyCorrelationMapService_Build_CollapsesMirroredCapitalEdges(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(18)).Return(&models.Company{ID: 18, IsActive: true, Name: "親会社", NameReading: "おや"}, nil)
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 18, IsActive: true, Name: "親会社", NameReading: "おや"},
		{ID: 20, IsActive: true, Name: "子会社", NameReading: "こ"},
	}, nil)

	r100 := 100.0
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{
		18: {CompanyID: 18, MarketType: "prime", IsListed: true},
	}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{
		{ID: 1, IsActive: true, ParentID: ptrUint(18), ChildID: ptrUint(20), RelationType: "capital_subsidiary", Ratio: &r100},
		{ID: 2, IsActive: true, ParentID: ptrUint(20), ChildID: ptrUint(18), RelationType: "capital_subsidiary", Ratio: &r100},
	}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	got, err := svc.Build(context.Background(), 18)
	require.NoError(t, err)

	require.Len(t, got.CapitalEdges, 1)
	assert.Equal(t, uint(18), got.CapitalEdges[0].ParentID)
	assert.Equal(t, uint(20), got.CapitalEdges[0].ChildID)
	assert.Equal(t, []uint{20}, got.Meta.DirectChildIDs)
	assert.Empty(t, got.Meta.DirectParentIDs)
}

func TestCompanyCorrelationMapService_Build_BusinessDirectionNotTrusted(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, IsActive: true, Name: "A"}, nil)
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 1, IsActive: true, Name: "A"},
		{ID: 2, IsActive: true, Name: "B"},
	}, nil)

	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{
		capitalRel(1, 2, "capital_subsidiary"),
		businessRel(1, 2, "business_partner", "在庫管理システムを提供"),
	}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	got, err := svc.Build(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, got.BusinessEdges, 1)
	// from/to は取得起点→相手であり提供側→利用側ではない
	assert.False(t, got.BusinessEdges[0].DirectionKnown)
	var focus company.CorrelationMapNode
	for _, n := range got.Nodes {
		if n.IsFocus {
			focus = n
		}
	}
	assert.Equal(t, "/company/1", focus.DetailPath)
}

func TestCompanyCorrelationMapService_Build_IncludesBusinessOnlyPartnerFromEitherEnd(t *testing.T) {
	rows := []models.Company{
		{ID: 1, Name: "A", IsActive: true},
		{ID: 2, Name: "B", IsActive: true},
	}
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&rows[0], nil)
	companyRepo.On("FindByID", uint(2)).Return(&rows[1], nil)
	companyRepo.On("FindByIDs", mock.Anything).Return(rows, nil)

	relation := businessRel(1, 2, "business_partner", "共同で開発する")
	relation.ID = 1
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{relation}, nil)
	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)

	for _, focusID := range []uint{1, 2} {
		t.Run(fmt.Sprint(focusID), func(t *testing.T) {
			got, err := svc.Build(context.Background(), focusID)
			require.NoError(t, err)
			require.Len(t, got.Nodes, 2)
			assert.ElementsMatch(t, []uint{1, 2}, []uint{got.Nodes[0].ID, got.Nodes[1].ID})
			assert.Empty(t, got.CapitalEdges)
			require.Len(t, got.BusinessEdges, 1)
			assert.Equal(t, uint(1), got.BusinessEdges[0].FromID)
			assert.Equal(t, uint(2), got.BusinessEdges[0].ToID)
			assert.True(t, got.Meta.HasRegisteredBusinessPartners)
		})
	}
}

func TestCompanyCorrelationMapService_Build_DistinguishesMissingAndUnavailablePartners(t *testing.T) {
	for _, tt := range []struct {
		name       string
		registered bool
		inactive   bool
		maxNodes   int
		truncated  bool
	}{
		{name: "no relationship", maxNodes: 2},
		{name: "inactive partner", registered: true, inactive: true, maxNodes: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			maxNodes := company.RelationGraphMaxNodes
			company.RelationGraphMaxNodes = tt.maxNodes
			t.Cleanup(func() { company.RelationGraphMaxNodes = maxNodes })
			rows := []models.Company{
				{ID: 1, Name: "A", IsActive: true},
				{ID: 2, Name: "B", IsActive: !tt.inactive},
			}
			companyRepo := &mocks.CompanyRepositoryMock{}
			companyRepo.On("FindByID", uint(1)).Return(&rows[0], nil)
			companyRepo.On("FindByIDs", mock.Anything).Return(rows, nil)
			var relations []models.CompanyRelation
			if tt.registered {
				relations = append(relations, businessRel(1, 2, "business_partner", "共同で開発する"))
			}
			relRepo := &relationRepoMock{}
			relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
			relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return(relations, nil)
			svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)

			got, err := svc.Build(context.Background(), 1)
			require.NoError(t, err)
			require.Len(t, got.Nodes, 1)
			assert.Equal(t, uint(1), got.Nodes[0].ID)
			assert.Empty(t, got.BusinessEdges)
			assert.False(t, got.Meta.HasRegisteredBusinessPartners)
			assert.Equal(t, tt.truncated, got.Meta.Truncated)
		})
	}
}

func TestCompanyCorrelationMapService_Build_SeparateCapitalAndBusinessLimits(t *testing.T) {
	previous := company.RelationGraphMaxNodes
	company.RelationGraphMaxNodes = 3
	t.Cleanup(func() { company.RelationGraphMaxNodes = previous })
	rows := []models.Company{
		{ID: 1, Name: "Root", IsActive: true},
		{ID: 2, Name: "Child", IsActive: true},
		{ID: 3, Name: "Grandchild", IsActive: true},
		{ID: 4, Name: "Hidden", IsActive: false},
		{ID: 5, Name: "Z", IsActive: true},
		{ID: 6, Name: "A", IsActive: true},
		{ID: 7, Name: "B", IsActive: true},
		{ID: 8, Name: "Verified", IsActive: true},
	}
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&rows[0], nil)
	companyRepo.On("FindByIDs", mock.Anything).Return(rows, nil)
	verified := businessRel(1, 8, "business_partner", "")
	verified.VerificationStatus = "verified"
	relations := []models.CompanyRelation{
		capitalRel(1, 2, "capital_subsidiary"), capitalRel(2, 3, "capital_subsidiary"),
		capitalRel(1, 4, "capital_subsidiary"), capitalRel(4, 5, "capital_subsidiary"),
		businessRel(1, 4, "business_partner", ""), businessRel(1, 1, "business_partner", ""),
		businessRel(1, 5, "business_partner", ""), businessRel(1, 6, "business_partner", ""),
		businessRel(1, 7, "business_partner", ""), verified,
		capitalRel(6, 7, "capital_subsidiary"), businessRel(2, 3, "business_partner", ""),
	}
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return(relations, nil)
	got, err := company.NewCompanyCorrelationMapService(companyRepo, relRepo).Build(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, got.CapitalEdges, 2)
	require.Len(t, got.BusinessEdges, 3)
	assert.False(t, got.Meta.Truncated)
	assert.True(t, got.Meta.BusinessTruncated)
	assert.True(t, got.Meta.HasRegisteredBusinessPartners)
	ids := []uint{}
	for _, edge := range got.BusinessEdges {
		ids = append(ids, edge.ToID)
	}
	assert.ElementsMatch(t, []uint{6, 7, 8}, ids)
}

func TestCompanyCorrelationMapService_Build_StillIncludesBusinessWhenCapitalIsFull(t *testing.T) {
	previous := company.RelationGraphMaxNodes
	company.RelationGraphMaxNodes = 2
	t.Cleanup(func() { company.RelationGraphMaxNodes = previous })
	rows := []models.Company{{ID: 1, Name: "Root", IsActive: true}, {ID: 2, Name: "Child", IsActive: true}, {ID: 3, Name: "Grandchild", IsActive: true}, {ID: 4, Name: "Partner", IsActive: true}}
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&rows[0], nil)
	companyRepo.On("FindByIDs", mock.Anything).Return(rows, nil)
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{capitalRel(1, 2, "capital_subsidiary"), capitalRel(2, 3, "capital_subsidiary"), businessRel(1, 4, "business_partner", "")}, nil)
	got, err := company.NewCompanyCorrelationMapService(companyRepo, relRepo).Build(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, got.CapitalEdges, 1)
	require.Len(t, got.BusinessEdges, 1)
	assert.True(t, got.Meta.Truncated)
	assert.False(t, got.Meta.BusinessTruncated)
}

func TestCompanyCorrelationMapService_Build_DepthLimitIgnoresExcludedNodes(t *testing.T) {
	previous := company.RelationGraphMaxDepth
	company.RelationGraphMaxDepth = 1
	t.Cleanup(func() { company.RelationGraphMaxDepth = previous })
	rows := []models.Company{{ID: 1, Name: "Root", IsActive: true}, {ID: 2, Name: "Child", IsActive: true}, {ID: 3, Name: "Hidden", IsGuestEntry: true, DataStatus: "draft", IsActive: true}}
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&rows[0], nil)
	companyRepo.On("FindByIDs", mock.Anything).Return(rows, nil)
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{capitalRel(1, 2, "capital_subsidiary"), capitalRel(2, 3, "capital_subsidiary")}, nil)
	got, err := company.NewCompanyCorrelationMapService(companyRepo, relRepo).Build(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, got.CapitalEdges, 1)
	assert.False(t, got.Meta.Truncated)
}

func TestCompanyCorrelationMapService_Build_HidesUnpublishedGuestEntry(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, IsActive: true, Name: "公開企業"}, nil)
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 1, IsActive: true, Name: "公開企業"},
		{ID: 99, Name: "ゲスト投稿", DataStatus: "draft", IsGuestEntry: true, IsActive: true},
	}, nil)

	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{
		capitalRel(1, 99, "capital_subsidiary"),
	}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	got, err := svc.Build(context.Background(), 1)
	require.NoError(t, err)
	for _, n := range got.Nodes {
		assert.NotEqual(t, uint(99), n.ID)
	}
	assert.Empty(t, got.CapitalEdges)
	assert.Empty(t, got.Meta.DirectChildIDs)
}

// 公開API。審査前のゲスト投稿企業は、事業の比較でも返さない。
func TestCompanyCorrelationMapService_CompareBusiness_HidesUnpublishedGuestEntry(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 1, IsActive: true, Name: "公開企業", MainBusiness: "事業A"},
		{ID: 99, Name: "ゲスト投稿", MainBusiness: "事業B", DataStatus: "draft", IsGuestEntry: true, IsActive: true},
	}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, &relationRepoMock{})
	_, err := svc.CompareBusiness(1, 99)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

// tagRepoStub は事業タグの読み出しを固定値で返す。
type tagRepoStub struct {
	byID     map[uint][]string
	askedIDs []uint
}

func (s *tagRepoStub) ListAll(context.Context) ([]models.BusinessTag, error) { return nil, nil }
func (s *tagRepoStub) NamesByCompanyIDs(_ context.Context, ids []uint) (map[uint][]string, error) {
	s.askedIDs = ids
	return s.byID, nil
}
func (s *tagRepoStub) ReplaceForCompany(context.Context, uint, []string) error { return nil }

func TestCompanyCorrelationMapService_Build_BusinessTags(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "親", IsActive: true}, nil)
	all := []models.Company{{ID: 1, Name: "親", Industry: "情報通信業", IsActive: true}}
	rels := []models.CompanyRelation{}
	for i := 2; i <= 7; i++ {
		all = append(all, models.Company{ID: uint(i), Name: string(rune('A' + i - 2)), NameReading: string(rune('a' + i - 2)), IsActive: true})
		rels = append(rels, capitalRel(1, uint(i), "capital_subsidiary"))
	}
	companyRepo.On("FindByIDs", mock.Anything).Return(all, nil)
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return(rels, nil)

	// 7 は初期表示の4社に入らない（読み仮名順で最後）
	tags := &tagRepoStub{byID: map[uint][]string{7: {"クラウド", "業務システム"}}}
	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	svc.SetBusinessTagRepository(tags)
	got, err := svc.Build(context.Background(), 1)
	require.NoError(t, err)
	require.NotContains(t, got.Meta.InitialChildIDs, uint(7))
	assert.Len(t, tags.askedIDs, 7, "返すノード全件をまとめて引く")

	for _, n := range got.Nodes {
		switch n.ID {
		case 7:
			assert.Equal(t, []string{"クラウド", "業務システム"}, n.BusinessTags)
			assert.Equal(t, "available", n.BusinessTagsStatus)
		default:
			// 業種があってもタグとして補わない
			assert.Equal(t, []string{}, n.BusinessTags)
			assert.Equal(t, "unavailable", n.BusinessTagsStatus)
		}
	}
}

// SOCAIAGENT-694: 停止中(is_active=false)の企業は、ゲスト投稿でなくても相関図に出さない。
func TestCompanyCorrelationMapService_Build_HidesInactiveCompany(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "公開企業", IsActive: true}, nil)
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 1, Name: "公開企業", IsActive: true},
		{ID: 98, Name: "停止中企業", DataStatus: "published", IsActive: false},
	}, nil)

	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{
		capitalRel(1, 98, "capital_subsidiary"),
	}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	got, err := svc.Build(context.Background(), 1)
	require.NoError(t, err)
	for _, n := range got.Nodes {
		assert.NotEqual(t, uint(98), n.ID)
	}
	assert.Empty(t, got.CapitalEdges)
}

// 停止中の企業そのものの相関図は返さない。
func TestCompanyCorrelationMapService_Build_InactiveFocusNotFound(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(98)).Return(&models.Company{ID: 98, Name: "停止中企業", IsActive: false}, nil)
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{{ID: 98, Name: "停止中企業", IsActive: false}}, nil)
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{}, nil)

	svc := company.NewCompanyCorrelationMapService(companyRepo, relRepo)
	_, err := svc.Build(context.Background(), 98)
	require.Error(t, err)
}

// SOCAIAGENT-1000: 比率が空の資本関係は、API の JSON に ratio のキーを出さない（omitempty。数値を補わない）。
// 比率がある関係は、その値をそのまま返す。
func TestCompanyCorrelationMapService_Build_RatioJSON(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, IsActive: true, Name: "起点", NameReading: "きてん"}, nil)
	companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
		{ID: 1, IsActive: true, Name: "起点", NameReading: "きてん"},
		{ID: 2, IsActive: true, Name: "子会社A", NameReading: "あ"},
		{ID: 3, IsActive: true, Name: "子会社B", NameReading: "い"},
		{ID: 4, IsActive: true, Name: "子会社C", NameReading: "う"},
	}, nil)

	known, estimated := 45.0, 100.0
	withRatio := capitalRel(1, 3, "capital_subsidiary")
	withRatio.Ratio = &known
	withRatio.SourceURL = "https://example.com/report.pdf" // 出典つき
	noSource := capitalRel(1, 4, "capital_subsidiary")
	noSource.Ratio = &estimated // 出典の無い比率（AI 推定）
	relRepo := &relationRepoMock{}
	relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
	relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{
		capitalRel(1, 2, "capital_subsidiary"), // 比率が空
		withRatio,
		noSource,
	}, nil)

	got, err := company.NewCompanyCorrelationMapService(companyRepo, relRepo).Build(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, got.CapitalEdges, 3)

	tests := []struct {
		childID uint
		wantKey bool
		want    any
	}{
		{2, false, nil}, // 比率が空なら ratio のキー自体を出さない
		{3, true, 45.0}, // 出典つきの比率はその値
		{4, false, nil}, // 出典の無い比率は返さない（SOCAIAGENT-1001）
	}
	byChild := map[uint]company.CorrelationMapCapitalEdge{}
	for _, edge := range got.CapitalEdges {
		byChild[edge.ChildID] = edge
	}
	for _, tt := range tests {
		edge, ok := byChild[tt.childID]
		require.True(t, ok, "child_id=%d の辺が無い", tt.childID)
		raw, err := json.Marshal(edge)
		require.NoError(t, err)
		var body map[string]any
		require.NoError(t, json.Unmarshal(raw, &body))
		ratio, has := body["ratio"]
		assert.Equal(t, tt.wantKey, has, "child_id=%d の ratio キーの有無", tt.childID)
		assert.Equal(t, tt.want, ratio, "child_id=%d", tt.childID)
	}
}
