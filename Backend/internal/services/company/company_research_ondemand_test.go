package company_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/company"
)

func TestDetectResearchFactKinds(t *testing.T) {
	assert.Equal(t, []company.ResearchFactKind{company.ResearchKindEmployees}, company.DetectResearchFactKinds("従業員数は何人？"))
	got := company.DetectResearchFactKinds("売上高と平均年齢を教えて")
	assert.ElementsMatch(t, []company.ResearchFactKind{company.ResearchKindNetSales, company.ResearchKindAverageAge}, got)
	assert.Empty(t, company.DetectResearchFactKinds("社長の趣味は？"))
}

type fakeOnDemandFiller struct {
	calls int
	fn    func(ctx context.Context, c *models.Company, kinds []company.ResearchFactKind) (bool, error)
}

func (f *fakeOnDemandFiller) FillMissing(ctx context.Context, c *models.Company, kinds []company.ResearchFactKind) (bool, error) {
	f.calls++
	return f.fn(ctx, c, kinds)
}

type seqLLM struct {
	replies []string
	calls   int
}

func (f *seqLLM) ChatCompletionJSON(_ context.Context, _, _ string, _ float32, _ int, _ ...string) (string, error) {
	i := f.calls
	f.calls++
	if i >= len(f.replies) {
		return `{"status":"not_found","answer":"","source_ids":[]}`, nil
	}
	return f.replies[i], nil
}
func (f *seqLLM) ReportProxyUsage(context.Context, openai.ProxyUsage) {}

func TestResearchChat_OnDemandFillThenAnswer(t *testing.T) {
	t.Setenv("COMPANY_RESEARCH_CHAT_ENABLED", "true")
	t.Setenv("COMPANY_RESEARCH_ONDEMAND_FILL", "true")

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "合成テック", IsActive: true}, nil)

	research := &fakeResearch{}
	filler := &fakeOnDemandFiller{
		fn: func(_ context.Context, c *models.Company, kinds []company.ResearchFactKind) (bool, error) {
			assert.Equal(t, uint(1), c.ID)
			assert.Equal(t, []company.ResearchFactKind{company.ResearchKindEmployees}, kinds)
			research.facts = append(research.facts, models.CompanyFact{
				CompanyID: 1, Field: "employees_single", Value: "120", Unit: "人",
				SourceType: models.ResearchSourceWebSearch, SourceURL: "https://example.com",
			})
			return true, nil
		},
	}
	llm := &seqLLM{replies: []string{
		`{"status":"not_found","answer":"","source_ids":[]}`,
		`{"status":"answered","answer":"従業員数は120人（単体）です。","source_ids":["M2"]}`,
	}}
	svc := company.NewResearchChatService(repo, research, &fakeQuerier{}, llm, &fakeQuota{})
	svc.SetOnDemandFiller(filler)

	ans, err := svc.Ask(context.Background(), 7, 1, 0, "従業員数は？")
	require.NoError(t, err)
	assert.Equal(t, "answered", ans.Status)
	assert.Contains(t, ans.Answer, "120")
	assert.Equal(t, 2, llm.calls)
	assert.Equal(t, 1, filler.calls)
}

func TestResearchChat_OnDemandDisabledSkipsFill(t *testing.T) {
	t.Setenv("COMPANY_RESEARCH_CHAT_ENABLED", "true")
	t.Setenv("COMPANY_RESEARCH_ONDEMAND_FILL", "")

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "合成テック", IsActive: true}, nil)
	filler := &fakeOnDemandFiller{fn: func(context.Context, *models.Company, []company.ResearchFactKind) (bool, error) {
		t.Fatal("should not fill when flag off")
		return false, nil
	}}
	llm := &fakeLLM{reply: `{"status":"not_found","answer":"","source_ids":[]}`}
	svc := company.NewResearchChatService(repo, &fakeResearch{}, &fakeQuerier{}, llm, &fakeQuota{})
	svc.SetOnDemandFiller(filler)

	ans, err := svc.Ask(context.Background(), 7, 1, 0, "従業員数は？")
	require.NoError(t, err)
	assert.Equal(t, "not_found", ans.Status)
	assert.Zero(t, filler.calls)
}

func TestResearchOnDemandFillService_SavesFactsAndCooldown(t *testing.T) {
	research := &fakeResearch{}
	search := &stubSearch{
		reply: `{"facts":[{"field":"employees_single","value":"99","unit":"人","as_of":"2025-03-31","source_url":"https://example.com"}]}`,
	}
	fill := company.NewTestResearchOnDemandFillService(research, search)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	fill.SetNowForTest(func() time.Time { return now })

	ok, err := fill.FillMissing(context.Background(), &models.Company{ID: 1, Name: "合成"}, []company.ResearchFactKind{company.ResearchKindEmployees})
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, 1, search.calls)
	require.Len(t, research.facts, 1)
	assert.Equal(t, "99", research.facts[0].Value)
	assert.Equal(t, models.ResearchSourceWebSearch, research.facts[0].SourceType)

	// 冷却中は再検索しない
	ok, err = fill.FillMissing(context.Background(), &models.Company{ID: 1, Name: "合成"}, []company.ResearchFactKind{company.ResearchKindEmployees})
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, 1, search.calls)
}

func TestResearchOnDemandFillService_MissStillCoolsDown(t *testing.T) {
	research := &fakeResearch{}
	search := &stubSearch{reply: `{"facts":[]}`}
	fill := company.NewTestResearchOnDemandFillService(research, search)
	ok, err := fill.FillMissing(context.Background(), &models.Company{ID: 1, Name: "合成"}, []company.ResearchFactKind{company.ResearchKindNetSales})
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, 1, search.calls)
	require.NotEmpty(t, research.docs)

	ok, err = fill.FillMissing(context.Background(), &models.Company{ID: 1, Name: "合成"}, []company.ResearchFactKind{company.ResearchKindNetSales})
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, 1, search.calls, "miss でも冷却して再検索しない")
}

type stubSearch struct {
	reply string
	err   error
	calls int
}

func (s *stubSearch) SearchLiteThenParse(context.Context, string, string, string, int) (string, string, error) {
	s.calls++
	return s.reply, "test", s.err
}
