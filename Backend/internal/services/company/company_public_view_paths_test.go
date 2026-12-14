package company_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/services/company"
)

// SOCAIAGENT-827: 法人番号が未解決の企業は、詳細 API 以外の経路（brief・相関図・比較・企業研究AI）でも
// AI 補完の説明を出さない。企業情報は合成データ。
const aiOnlyText = "AI補完の説明文"

func gateCompany(id uint, corporateNumber string) models.Company {
	return models.Company{
		ID: id, IsActive: true, Name: "合成社", Industry: "情報・通信", Location: "東京都",
		CorporateNumber: corporateNumber,
		MainBusiness:    aiOnlyText, Description: aiOnlyText, Culture: aiOnlyText, TechStack: `["` + aiOnlyText + `"]`,
	}
}

var gateCases = []struct {
	name            string
	corporateNumber string
	wantAIText      bool
}{
	{name: "法人番号未解決は説明を出さない", corporateNumber: "", wantAIText: false},
	{name: "法人番号解決済みは説明を出す", corporateNumber: "1234567890123", wantAIText: true},
}

func assertAIText(t *testing.T, want bool, got string) {
	t.Helper()
	if want {
		assert.Contains(t, got, aiOnlyText)
	} else {
		assert.NotContains(t, got, aiOnlyText)
	}
}

func TestBuildCompanyBrief_法人番号ゲート(t *testing.T) {
	for _, tc := range gateCases {
		t.Run(tc.name, func(t *testing.T) {
			c := gateCompany(1, tc.corporateNumber)
			brief := company.BuildCompanyBrief(&c, nil)
			assert.Contains(t, brief, "合成社") // 社名などの基本情報は残す
			assertAIText(t, tc.wantAIText, brief)
		})
	}
}

func TestCompanyCorrelationMapService_Build_法人番号ゲート(t *testing.T) {
	for _, tc := range gateCases {
		t.Run(tc.name, func(t *testing.T) {
			c := gateCompany(1, tc.corporateNumber)
			companyRepo := &mocks.CompanyRepositoryMock{}
			companyRepo.On("FindByID", uint(1)).Return(&c, nil)
			companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{c}, nil)
			relRepo := &relationRepoMock{}
			relRepo.On("GetMarketInfoByCompanyIDs", mock.Anything).Return(map[uint]*models.CompanyMarketInfo{}, nil)
			relRepo.On("GetRelationsByCompanyIDs", mock.Anything).Return([]models.CompanyRelation{}, nil)

			got, err := company.NewCompanyCorrelationMapService(companyRepo, relRepo).Build(context.Background(), 1)
			require.NoError(t, err)
			require.Len(t, got.Nodes, 1)
			n := got.Nodes[0]
			assert.Equal(t, "合成社", n.Name)
			assertAIText(t, tc.wantAIText, n.MainBusiness+n.Description+n.ShortBusiness)
			assert.Equal(t, tc.wantAIText, n.ShortBusinessKnown)
		})
	}
}

func TestCompanyCorrelationMapService_CompareBusiness_法人番号ゲート(t *testing.T) {
	for _, tc := range gateCases {
		t.Run(tc.name, func(t *testing.T) {
			companyRepo := &mocks.CompanyRepositoryMock{}
			companyRepo.On("FindByIDs", mock.Anything).Return([]models.Company{
				gateCompany(1, tc.corporateNumber), gateCompany(2, tc.corporateNumber),
			}, nil)

			got, err := company.NewCompanyCorrelationMapService(companyRepo, &relationRepoMock{}).CompareBusiness(1, 2)
			require.NoError(t, err)
			for _, side := range []string{"focus", "selected"} {
				m := got[side].(map[string]any)
				assertAIText(t, tc.wantAIText, m["main_business"].(string)+m["description"].(string)+m["short_business"].(string))
			}
		})
	}
}

func TestResearchChat_法人番号ゲート(t *testing.T) {
	for _, tc := range gateCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMPANY_RESEARCH_CHAT_ENABLED", "true")
			c := gateCompany(10, tc.corporateNumber)
			repo := &mocks.CompanyRepositoryMock{}
			repo.On("FindByID", uint(10)).Return(&c, nil)
			llm := &fakeLLM{reply: `{"status":"answered","answer":"回答","source_ids":["M1"]}`}
			svc := company.NewResearchChatService(repo, &fakeResearch{}, &fakeQuerier{}, llm, &fakeQuota{})
			_, err := svc.Ask(context.Background(), 7, 10, 0, "事業は？")
			require.NoError(t, err)
			assert.Contains(t, llm.prompt, "企業名: 合成社")
			assertAIText(t, tc.wantAIText, llm.prompt)
		})
	}
}
