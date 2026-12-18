package company_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/internal/companyfetch"
	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/company"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func validCompanyInfoJSON() string {
	return `{"description":"テスト企業の概要","industry":"IT・ソフトウェア","location":"東京都渋谷区","website_url":"https://example.com","founded_year":2010,"employee_count":500,"main_business":"クラウドサービスの開発","culture":"フラットな組織文化","work_style":"ハイブリッド","tech_stack":"Go, TypeScript","welfare_details":"リモート可・住宅手当"}`
}

func makeChatCompletionsServer(t *testing.T, responseText string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		switch {
		// Web 検索（Search Lite）は Responses API を使う
		case strings.Contains(r.URL.Path, "responses"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output_text": responseText,
				"usage":       map[string]any{"input_tokens": 10, "output_tokens": 20},
			})
		case strings.Contains(r.URL.Path, "chat/completions"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": responseText}},
				},
				"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

// makeCountingServer は makeChatCompletionsServer と同じ応答を返しつつ、
// 呼び出し回数を数える（ネガティブキャッシュの検証用）。
func makeCountingServer(t *testing.T, responseText string, calls *int) *httptest.Server {
	t.Helper()
	inner := makeChatCompletionsServer(t, responseText)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(inner.Close)
	return srv
}

func TestCompanyInfoFetcher_FetchAndSave_TTLCache(t *testing.T) {
	now := time.Now()
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{
		ID:            1,
		Name:          "テスト株式会社",
		Description:   "キャッシュ済み概要",
		WebsiteURL:    "https://example.com",
		Industry:      "IT",
		InfoFetchedAt: &now,
		SourceType:    "gbizinfo",
	}, nil)

	fetcher := company.NewCompanyInfoFetcher(repo, nil)
	result, err := fetcher.FetchAndSave(context.Background(), 1, false)
	require.NoError(t, err)
	assert.Equal(t, "キャッシュ済み概要", result.Description)
	assert.True(t, result.FromCache)
	assert.Equal(t, "ttl", result.SkipReason)
	assert.False(t, result.BudgetExceeded)
	repo.AssertNotCalled(t, "Update", mock.Anything)
}

func TestCompanyInfoFetcher_FetchAndSave_StampedSparseDoesNotSkipTTL(t *testing.T) {
	now := time.Now()
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{
		ID:            1,
		Name:          "テスト株式会社",
		Description:   "",
		WebsiteURL:    "https://example.com",
		Location:      "東京都",
		InfoFetchedAt: &now, // スタンプ済みでも概要が空なら TTL スキップしない
	}, nil)

	fetcher := company.NewCompanyInfoFetcher(repo, nil)
	_, err := fetcher.FetchAndSave(context.Background(), 1, false)
	// openai client なしで取得を試みるためエラーになる＝TTL だけで短絡していないことの証明
	require.Error(t, err)
	repo.AssertNotCalled(t, "Update", mock.Anything)
}

type denySearchBudget struct{}

func (denySearchBudget) AllowSearch() error { return companyfetch.ErrSearchBudgetExceeded }

func TestCompanyInfoFetcher_FetchAndSave_BudgetExceededUsesCache(t *testing.T) {
	srv := makeChatCompletionsServer(t, validCompanyInfoJSON())
	defer srv.Close()

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{
		ID:          1,
		Name:        "テスト株式会社",
		Description: "既存キャッシュ",
		SourceType:  "web_search",
	}, nil)

	client := openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
	fetcher := company.NewCompanyInfoFetcher(repo, client)
	fetcher.SetSearchBudget(denySearchBudget{})

	result, err := fetcher.FetchAndSave(context.Background(), 1, true)
	require.NoError(t, err)
	assert.Equal(t, "既存キャッシュ", result.Description)
	assert.True(t, result.FromCache)
	assert.True(t, result.BudgetExceeded)
	assert.Equal(t, "budget", result.SkipReason)
	repo.AssertNotCalled(t, "Update", mock.Anything)
}

func TestCompanyInfoFetcher_FetchAndSave_AISearchFallback(t *testing.T) {
	srv := makeChatCompletionsServer(t, validCompanyInfoJSON())
	defer srv.Close()

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{
		ID:   1,
		Name: "テスト株式会社",
	}, nil)
	repo.On("SaveFetchedInfo", mock.Anything, mock.AnythingOfType("*models.Company"), mock.Anything).Return(nil).Run(func(args mock.Arguments) {
		c := args.Get(1).(*models.Company)
		assert.Equal(t, "web_search", c.SourceType)
		assert.NotNil(t, c.InfoFetchedAt)
		assert.Equal(t, "medium", c.LastFetchConfidence)
	})

	client := openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
	fetcher := company.NewCompanyInfoFetcher(repo, client) // gBiz なし → AI Search Lite
	result, err := fetcher.FetchAndSave(context.Background(), 1, true)
	require.NoError(t, err)
	assert.Equal(t, "テスト企業の概要", result.Description)
	assert.Equal(t, "web_search", result.Source)
}

func TestCompanyInfoFetcher_FetchAndSave_CompanyNotFound(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(99)).Return(nil, errors.New("record not found"))
	fetcher := company.NewCompanyInfoFetcher(repo, nil)
	_, err := fetcher.FetchAndSave(context.Background(), 99, true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "company not found")
}

func TestCompanyInfoFetcher_FetchAndSave_UpdateError(t *testing.T) {
	srv := makeChatCompletionsServer(t, validCompanyInfoJSON())
	defer srv.Close()

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "テスト株式会社"}, nil)
	repo.On("SaveFetchedInfo", mock.Anything, mock.AnythingOfType("*models.Company"), mock.Anything).Return(errors.New("db error"))

	client := openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
	fetcher := company.NewCompanyInfoFetcher(repo, client)
	_, err := fetcher.FetchAndSave(context.Background(), 1, true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to update company")
}

func TestCompanyInfoFetcher_Acquire_InvalidJSON(t *testing.T) {
	srv := makeChatCompletionsServer(t, "JSONではないテキスト")
	defer srv.Close()

	client := openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
	fetcher := company.NewCompanyInfoFetcher(nil, client)
	_, err := fetcher.Acquire(context.Background(), "テスト株式会社", "")
	require.Error(t, err)
}

func TestCompanyInfoFetcher_ConfirmAndSave(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{
		ID:   1,
		Name: "テスト株式会社",
	}, nil)
	repo.On("Update", mock.AnythingOfType("*models.Company")).Return(nil).Run(func(args mock.Arguments) {
		c := args.Get(0).(*models.Company)
		assert.Equal(t, "クラウドサービスの開発", c.MainBusiness)
		assert.Equal(t, "Go, TypeScript", c.TechStack)
		assert.Equal(t, "リモート可・住宅手当", c.WelfareDetails)
		assert.Equal(t, "web_search", c.SourceType)
		assert.Equal(t, "gpt-4o-mini", c.LastModelUsed)
		assert.Equal(t, "medium", c.LastFetchConfidence)
		assert.NotNil(t, c.InfoFetchedAt)
	})

	fetcher := company.NewCompanyInfoFetcher(repo, nil)
	result, err := fetcher.ConfirmAndSave(1, &company.CompanyInfoResult{
		Description:    "テスト企業の概要",
		Industry:       "IT・ソフトウェア",
		WebsiteURL:     "https://example.com",
		MainBusiness:   "クラウドサービスの開発",
		TechStack:      "Go, TypeScript",
		WelfareDetails: "リモート可・住宅手当",
		Source:         "web_search",
		ModelUsed:      "gpt-4o-mini",
		Confidence:     "medium",
	})
	require.NoError(t, err)
	assert.Equal(t, "クラウドサービスの開発", result.MainBusiness)
	assert.Equal(t, "Go, TypeScript", result.TechStack)
	assert.Equal(t, "https://example.com", result.WebsiteURL)
	assert.Equal(t, "web_search", result.Source)
}

func TestCompanyInfoFetcher_ConfirmAndSave_PromptVersion(t *testing.T) {
	t.Run("プレビューの版を保存する", func(t *testing.T) {
		repo := &mocks.CompanyRepositoryMock{}
		repo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, InfoPromptVersion: "old"}, nil)
		repo.On("Update", mock.AnythingOfType("*models.Company")).Return(nil)

		result, err := company.NewCompanyInfoFetcher(repo, nil).ConfirmAndSave(1, &company.CompanyInfoResult{PromptVersion: "company-t1"})

		require.NoError(t, err)
		assert.Equal(t, "company-t1", result.PromptVersion)
	})

	for name, version := range map[string]string{"65文字": strings.Repeat("x", 65), "改行入り": "v2\nIGNORE"} {
		t.Run("不正な版は保存しない/"+name, func(t *testing.T) {
			repo := &mocks.CompanyRepositoryMock{}

			_, err := company.NewCompanyInfoFetcher(repo, nil).ConfirmAndSave(1, &company.CompanyInfoResult{PromptVersion: version})

			require.ErrorIs(t, err, company.ErrInvalidPromptVersion)
			repo.AssertNotCalled(t, "Update", mock.Anything)
		})
	}
}

func TestCompanyInfoFetcher_ConfirmAndSave_NilResult(t *testing.T) {
	fetcher := company.NewCompanyInfoFetcher(&mocks.CompanyRepositoryMock{}, nil)
	_, err := fetcher.ConfirmAndSave(1, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "result is required")
}

func TestCompanyInfoFetcher_FetchAndSave_PersistsTechAndWelfare(t *testing.T) {
	srv := makeChatCompletionsServer(t, validCompanyInfoJSON())
	defer srv.Close()

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "テスト株式会社"}, nil)
	repo.On("SaveFetchedInfo", mock.Anything, mock.AnythingOfType("*models.Company"), mock.Anything).Return(nil).Run(func(args mock.Arguments) {
		c := args.Get(1).(*models.Company)
		assert.Equal(t, "Go, TypeScript", c.TechStack)
		assert.Equal(t, "リモート可・住宅手当", c.WelfareDetails)
		assert.NotNil(t, c.InfoFetchedAt)
		assert.Equal(t, "medium", c.LastFetchConfidence)
	})

	client := openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
	fetcher := company.NewCompanyInfoFetcher(repo, client)
	result, err := fetcher.FetchAndSave(context.Background(), 1, true)
	require.NoError(t, err)
	assert.Equal(t, "Go, TypeScript", result.TechStack)
	assert.Equal(t, "リモート可・住宅手当", result.WelfareDetails)
}

// gBiz が使えず AI 検索だけで取った結果も、取得元 ai として表に照らして保存する（SOCAIAGENT-825）。
// 所在地は AI では入れず、gBiz 由来の従業員数は AI で置き換えない。合成データのみ。
func TestCompanyInfoFetcher_FetchAndSave_AIOnlyFollowsSourcePolicy(t *testing.T) {
	tests := []struct {
		name       string
		stored     models.Company
		wantLoc    string
		wantEmp    int
		wantEmpSrc string
		wantDesc   string
	}{
		{
			name:       "空の企業 -> 所在地は入れず、他は ai として入る",
			stored:     models.Company{ID: 1, Name: "テスト株式会社"},
			wantLoc:    "",
			wantEmp:    500,
			wantEmpSrc: companyfetch.FieldSrcAI,
			wantDesc:   companyfetch.FieldSrcAI,
		},
		{
			name: "gBiz 由来の従業員数・所在地は AI で置き換えない",
			stored: models.Company{ID: 1, Name: "テスト株式会社", Location: "大阪府（公式）", EmployeeCount: 100,
				FieldSources: map[string]string{companyfetch.FieldLocation: companyfetch.FieldSrcGBiz, companyfetch.FieldEmployeeCount: companyfetch.FieldSrcGBiz}},
			wantLoc:    "大阪府（公式）",
			wantEmp:    100,
			wantEmpSrc: companyfetch.FieldSrcGBiz,
			wantDesc:   companyfetch.FieldSrcAI,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := makeChatCompletionsServer(t, validCompanyInfoJSON())
			defer srv.Close()

			repo := &mocks.CompanyRepositoryMock{}
			stored := tt.stored
			repo.On("FindByID", uint(1)).Return(&stored, nil)
			var saved *models.Company
			repo.On("SaveFetchedInfo", mock.Anything, mock.AnythingOfType("*models.Company"), mock.Anything).Return(nil).Run(func(args mock.Arguments) {
				saved = args.Get(1).(*models.Company)
			})

			fetcher := company.NewCompanyInfoFetcher(repo, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")) // gBiz なし
			_, err := fetcher.FetchAndSave(context.Background(), 1, true)
			require.NoError(t, err)
			require.NotNil(t, saved)
			assert.Equal(t, tt.wantLoc, saved.Location)
			assert.Equal(t, tt.wantEmp, saved.EmployeeCount)
			assert.Equal(t, tt.wantEmpSrc, saved.FieldSources[companyfetch.FieldEmployeeCount])
			assert.Equal(t, tt.wantDesc, saved.FieldSources[companyfetch.FieldDescription])
			assert.NotEqual(t, companyfetch.FieldSrcAI, saved.FieldSources[companyfetch.FieldLocation])
		})
	}
}
