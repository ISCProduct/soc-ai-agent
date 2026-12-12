package company

import (
	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type fakeCompanyLookup struct {
	exact        map[string]*models.Company
	partial      []models.CompanyName
	lastQuery    string
	lastLimit    int
	findAllCalls int
	findAllErr   error
}

func (f *fakeCompanyLookup) FindByName(name string) (*models.Company, error) {
	if c, ok := f.exact[name]; ok {
		return c, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeCompanyLookup) FindAllActiveNames(q string, limit int) ([]models.CompanyName, error) {
	f.lastQuery = q
	f.lastLimit = limit
	f.findAllCalls++
	if f.findAllErr != nil {
		return nil, f.findAllErr
	}
	qKey := normalizeCompanyKey(q)
	var out []models.CompanyName
	for _, n := range f.partial {
		if qKey == "" || strings.Contains(normalizeCompanyKey(n.Name), qKey) || strings.Contains(n.Name, q) {
			out = append(out, n)
		}
	}
	return out, nil
}

func TestNormalizeCompanyKey(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"株式会社テスト", "テスト"},
		{"  Test Corp  ", "testcorp"},
		{"（株）サンプル", "サンプル"},
	}
	for _, tc := range cases {
		got := normalizeCompanyKey(tc.in)
		if got != tc.want {
			t.Fatalf("normalizeCompanyKey(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseValidationJSON(t *testing.T) {
	raw := `説明文 {"exists":true,"canonical_name":"株式会社サンプル","evidence_urls":["https://example.com"],"confidence":"high","description":"IT"} 終わり`
	got, err := parseValidationJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Exists || got.CanonicalName != "株式会社サンプル" {
		t.Fatalf("unexpected parse result: %+v", got)
	}
	if len(got.EvidenceURLs) != 1 {
		t.Fatalf("evidence urls: %v", got.EvidenceURLs)
	}
}

func TestCompanyValidationService_DBHitSkipsWebSearch(t *testing.T) {
	repo := &fakeCompanyLookup{
		exact: map[string]*models.Company{
			"株式会社実在": {ID: 10, Name: "株式会社実在", WebsiteURL: "https://real.example", Description: "実在企業"},
		},
	}
	svc := NewCompanyValidationService(repo, nil)
	result, err := svc.Validate(context.Background(), "株式会社実在")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Exists || result.Source != "db" || result.CompanyID == nil || *result.CompanyID != 10 {
		t.Fatalf("unexpected result: %+v", result)
	}

	result2, err := svc.Validate(context.Background(), "株式会社実在")
	if err != nil {
		t.Fatal(err)
	}
	if !result2.FromCache || result2.Source != "cache" {
		t.Fatalf("expected cache hit: %+v", result2)
	}
}

func TestCompanyValidationService_PartialSingleDBHit(t *testing.T) {
	repo := &fakeCompanyLookup{
		exact: map[string]*models.Company{},
		partial: []models.CompanyName{
			{ID: 3, Name: "株式会社ユニーク"},
		},
	}
	svc := NewCompanyValidationService(repo, nil)
	result, err := svc.Validate(context.Background(), "ユニーク")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Exists || result.Source != "db" || result.CanonicalName != "株式会社ユニーク" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if repo.lastLimit != companyNameValidateLimit {
		t.Fatalf("FindAllActiveNames limit = %d, want %d", repo.lastLimit, companyNameValidateLimit)
	}
}

func TestCompanyValidationService_RejectsEmpty(t *testing.T) {
	svc := NewCompanyValidationService(nil, nil)
	_, err := svc.Validate(context.Background(), "  ")
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want ValidationError, got %v", err)
	}
}

func TestCompanyValidationService_NoOpenAIReturnsUnavailable(t *testing.T) {
	svc := NewCompanyValidationService(&fakeCompanyLookup{exact: map[string]*models.Company{}}, nil)
	result, err := svc.Validate(context.Background(), "架空株式会社XYZ999")
	if !errors.Is(err, openai.ErrAIUnavailable) {
		t.Fatalf("want ErrAIUnavailable, got result=%+v err=%v", result, err)
	}
}

func TestCompanyValidationService_SearchCandidatesNoOpenAIReturnsUnavailable(t *testing.T) {
	svc := NewCompanyValidationService(&fakeCompanyLookup{exact: map[string]*models.Company{}}, nil)
	results, err := svc.SearchCandidates(context.Background(), "未知企業ABC", true)
	if !errors.Is(err, openai.ErrAIUnavailable) {
		t.Fatalf("want ErrAIUnavailable, got results=%+v err=%v", results, err)
	}
}

type denyValidationSearchBudget struct{}

func (denyValidationSearchBudget) AllowSearch() error {
	return companyfetch.ErrSearchBudgetExceeded
}

func TestCompanyValidationService_SearchCandidatesPropagatesWebSearchFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)

	svc := NewCompanyValidationService(
		&fakeCompanyLookup{exact: map[string]*models.Company{}},
		openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"),
	)
	_, err := svc.SearchCandidates(context.Background(), "未知企業ABC", true)
	if err == nil {
		t.Fatal("WEB検索の失敗をエラーとして返す")
	}
	if errors.Is(err, companyfetch.ErrSearchBudgetExceeded) {
		t.Fatal("上流の失敗を予算超過にしてはいけない")
	}
	var ve *shared.ValidationError
	if errors.As(err, &ve) {
		t.Fatalf("上流の失敗を入力エラーにしてはいけない: %v", err)
	}
}

func TestCompanyValidationService_SearchCandidatesBudgetExceeded(t *testing.T) {
	svc := NewCompanyValidationService(
		&fakeCompanyLookup{exact: map[string]*models.Company{}},
		openai.NewWithBaseURL("http://127.0.0.1:1", "gpt-4o-mini"),
	)
	svc.SetSearchBudget(denyValidationSearchBudget{})
	_, err := svc.SearchCandidates(context.Background(), "未知企業ABC", true)
	if !errors.Is(err, companyfetch.ErrSearchBudgetExceeded) {
		t.Fatalf("want ErrSearchBudgetExceeded, got %v", err)
	}
}

func TestCompanyValidationService_SearchCandidatesSkipsWebWhenDBHits(t *testing.T) {
	repo := &fakeCompanyLookup{partial: []models.CompanyName{{ID: 1, Name: "登録済み株式会社"}}}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	svc := NewCompanyValidationService(
		repo,
		openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"),
	)
	out, err := svc.SearchCandidates(context.Background(), "登録済み", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 || out[0].Source != "db" {
		t.Fatalf("DB候補を返す: %+v", out)
	}
	if hits != 0 {
		t.Fatalf("DBに当たっているのに web_search を %d 回呼んだ", hits)
	}
	if repo.lastLimit != companyNameSuggestLimit {
		t.Fatalf("FindAllActiveNames limit = %d, want %d", repo.lastLimit, companyNameSuggestLimit)
	}
}

func TestCompanyValidationService_WebSearchSuccess(t *testing.T) {
	const body = `{"output_text":"{\"exists\":true,\"canonical_name\":\"架空電機\",\"evidence_urls\":[\"https://example.com\"],\"confidence\":\"high\",\"description\":\"電機\"}"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	svc := NewCompanyValidationService(
		&fakeCompanyLookup{exact: map[string]*models.Company{}},
		openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"),
	)
	result, err := svc.Validate(context.Background(), "架空電機")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Exists || result.CanonicalName != "架空電機" || result.Source != "web_search" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestCompanyValidationService_ParseFailureIsErrorAndNotRetriedImmediately(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"output_text":"not-json"}`))
	}))
	t.Cleanup(srv.Close)

	svc := NewCompanyValidationService(
		&fakeCompanyLookup{exact: map[string]*models.Company{}},
		openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"),
	)
	_, err := svc.SearchCandidates(context.Background(), "読めない企業", true)
	if err == nil {
		t.Fatal("パース失敗を成功にしてはいけない")
	}
	_, err = svc.SearchCandidates(context.Background(), "読めない企業", true)
	if err == nil {
		t.Fatal("クールダウン中も失敗のまま返す")
	}
	if hits != 1 {
		t.Fatalf("失敗の直後に web_search を再課金した: hits=%d", hits)
	}
}

// SOCAIAGENT-849: DB の企業名検索が失敗したら、Web 確認へ進みつつログに残す（入力の企業名は出さない）。
func TestCompanyValidationService_LogsDBNameSearchFailure(t *testing.T) {
	const secret = "架空秘密商事"

	tests := []struct {
		name string
		// call は対象を呼び、Web 確認のサーバーへの呼び出し回数を受け取って、続きの振る舞いを確かめる。
		call func(t *testing.T, svc *CompanyValidationService, webHits func() int)
	}{
		{"候補検索はエラーにせず空で返す", func(t *testing.T, svc *CompanyValidationService, _ func() int) {
			out, err := svc.SearchCandidates(context.Background(), secret, false)
			if err != nil || len(out) != 0 {
				t.Fatalf("SearchCandidates = %+v, %v; want 空, nil", out, err)
			}
		}},
		{"実在チェックは Web 確認へ進む", func(t *testing.T, svc *CompanyValidationService, webHits func() int) {
			_, _ = svc.Validate(context.Background(), secret)
			if webHits() == 0 {
				t.Fatal("DB 検索の失敗後に Web 確認へ進んでいない")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
			}))
			t.Cleanup(srv.Close)

			buf := captureCompanyEntryLog(t)
			repo := &fakeCompanyLookup{findAllErr: errors.New("Error 1064: syntax error")}
			svc := NewCompanyValidationService(repo, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
			tt.call(t, svc, func() int { return int(hits.Load()) })

			got := buf.String()
			if !strings.Contains(got, "db name search failed err=Error 1064") {
				t.Fatalf("DB検索の失敗がログに出ていない: %q", got)
			}
			for _, line := range strings.Split(got, "\n") {
				if strings.Contains(line, "db name search failed") && strings.Contains(line, secret) {
					t.Fatalf("入力の企業名をログに出している: %q", line)
				}
			}
		})
	}
}

// SOCAIAGENT-894: 実在確認の Web 検索は、AI 費用の記録で feature=company_search になる。
// 呼び出し元が付けた機能名は保つ。本番と同じ openai.Client の記録（OnUsage）を通して確かめる
func TestCompanyValidationService_WebSearchRecordsCompanySearchFeature(t *testing.T) {
	const body = `{"output_text":"{\"exists\":true,\"canonical_name\":\"架空電機\",\"evidence_urls\":[\"https://example.com\"],\"confidence\":\"high\",\"description\":\"電機\"}","usage":{"input_tokens":10,"output_tokens":5}}`
	cases := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{name: "機能名が無ければ company_search", ctx: context.Background(), want: usagectx.FeatureCompanySearch},
		{name: "呼び出し元の機能名は保つ", ctx: usagectx.WithFeature(context.Background(), usagectx.FeatureResumeReview), want: usagectx.FeatureResumeReview},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			t.Cleanup(srv.Close)

			client := openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
			var features []string
			client.OnUsage = func(u openai.Usage) { features = append(features, u.Feature) }
			svc := NewCompanyValidationService(&fakeCompanyLookup{exact: map[string]*models.Company{}}, client)

			if _, err := svc.Validate(tc.ctx, "架空電機"); err != nil {
				t.Fatal(err)
			}
			if len(features) != 1 || features[0] != tc.want {
				t.Fatalf("記録された機能名 = %v, want [%s]", features, tc.want)
			}
		})
	}
}
