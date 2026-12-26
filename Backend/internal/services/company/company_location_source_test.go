package company

// 所在地は AI や gBiz の先頭ヒットでは決めない。商号が一致した法人の登記を使う。
// 合成データのみ。実在の法人番号・住所は使わない。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/companyfetch"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/gbizinfo"
	"Backend/internal/services/houjinbangou"
)

// numberHoujin は渡された法人番号が一致したときだけ登記を返す。先頭ヒットの取り違えを見逃さない。
type numberHoujin struct {
	corp houjinbangou.Corporation
}

func (numberHoujin) Enabled() bool { return true }
func (h *numberHoujin) FindByNumber(_ context.Context, number string) (*houjinbangou.Corporation, error) {
	if number != h.corp.CorporateNumber {
		return nil, nil
	}
	corp := h.corp
	return &corp, nil
}
func (h *numberHoujin) ResolveCorporateNumber(context.Context, string, string) (*houjinbangou.Corporation, error) {
	corp := h.corp
	return &corp, nil
}

func companyInfoAIServer(t *testing.T, responseText string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "responses"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output_text": responseText,
				"usage":       map[string]any{"input_tokens": 10, "output_tokens": 20},
			})
		case strings.Contains(r.URL.Path, "chat/completions"):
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
	t.Cleanup(srv.Close)
	return srv
}

func gbizNameServer(t *testing.T, hits []map[string]any) *gbizinfo.GBizInfoService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/hojin") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"hojin-infos": hits})
	}))
	t.Cleanup(srv.Close)
	return gbizinfo.NewGBizInfoService(&config.Config{GBizInfoBaseURL: srv.URL, GBizInfoToken: "test-token"}, nil, nil, nil)
}

func TestAcquire_先頭ヒットの別会社所在地を採らない(t *testing.T) {
	ai := companyInfoAIServer(t, `{"description":"架空の事業","industry":"IT","location":"北海道札幌市","website_url":"https://example.invalid","founded_year":2000,"employee_count":10,"main_business":"開発","culture":"","work_style":"","tech_stack":"","welfare_details":""}`)
	gbiz := gbizNameServer(t, []map[string]any{
		{"corporate_number": "1000000000001", "name": "株式会社別会社サイボウズ", "location": "大阪府大阪市北区", "company_url": "https://other.example.invalid", "employee_number": 3},
		{"corporate_number": "1000000000002", "name": "サイボウズ株式会社", "location": "東京都中央区日本橋", "company_url": "https://cybozu.example.invalid", "employee_number": 100},
	})
	f := NewCompanyInfoFetcher(nil, openai.NewWithBaseURL(ai.URL, "gpt-4o-mini"), gbiz)
	f.SetHoujinAddressFinder(&numberHoujin{corp: houjinbangou.Corporation{
		CorporateNumber: "1000000000002", PrefectureName: "東京都", CityName: "中央区", StreetNumber: "日本橋2-2-1",
	}})

	got, err := f.Acquire(context.Background(), "サイボウズ株式会社", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Location == "大阪府大阪市北区" || got.Location == "北海道札幌市" {
		t.Fatalf("別会社か AI の所在地が入った: %q", got.Location)
	}
	if got.Location != "東京都中央区日本橋2-2-1" {
		t.Fatalf("登記の所在地を期待: %q", got.Location)
	}
	if got.CorporateNumber != "1000000000002" {
		t.Fatalf("商号が一致した法人番号を期待: %q", got.CorporateNumber)
	}
	if got.FieldSources[companyfetch.FieldLocation] != companyfetch.FieldSrcHoujin {
		t.Fatalf("所在地の出所が法人番号ではない: %v", got.FieldSources)
	}
}

func TestAcquire_商号が一致しなければAIの所在地を入れない(t *testing.T) {
	ai := companyInfoAIServer(t, `{"description":"架空の事業","industry":"IT","location":"北海道札幌市","website_url":"https://example.invalid","founded_year":2000,"employee_count":10,"main_business":"開発","culture":"","work_style":"","tech_stack":"","welfare_details":""}`)
	gbiz := gbizNameServer(t, []map[string]any{
		{"corporate_number": "1000000000001", "name": "株式会社別会社", "location": "大阪府大阪市北区", "company_url": "https://other.example.invalid", "employee_number": 3},
	})
	f := NewCompanyInfoFetcher(nil, openai.NewWithBaseURL(ai.URL, "gpt-4o-mini"), gbiz)

	got, err := f.Acquire(context.Background(), "サイボウズ株式会社", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Location != "" {
		t.Fatalf("照合できない所在地が入った: %q", got.Location)
	}
}

func TestProvisionByName_法人番号と登記所在地を保存する(t *testing.T) {
	ai := companyInfoAIServer(t, `{"description":"架空の事業","industry":"IT","location":"北海道札幌市","website_url":"https://example.invalid","founded_year":2000,"employee_count":10,"main_business":"開発","culture":"","work_style":"","tech_stack":"","welfare_details":""}`)
	gbiz := gbizNameServer(t, []map[string]any{
		{"corporate_number": "1000000000002", "name": "サイボウズ株式会社", "location": "東京都中央区", "company_url": "https://cybozu.example.invalid", "employee_number": 100},
	})
	repo := &provisionRepoStub{}
	f := NewCompanyInfoFetcher(repo, openai.NewWithBaseURL(ai.URL, "gpt-4o-mini"), gbiz)
	f.SetHoujinAddressFinder(&numberHoujin{corp: houjinbangou.Corporation{
		CorporateNumber: "1000000000002", PrefectureName: "東京都", CityName: "中央区", StreetNumber: "日本橋2-2-1",
	}})

	got, err := f.ProvisionByName(context.Background(), "サイボウズ株式会社")
	if err != nil {
		t.Fatal(err)
	}
	if got.Location != "東京都中央区日本橋2-2-1" {
		t.Fatalf("保存値が違う: number=%q loc=%q", got.CorporateNumber, got.Location)
	}
	if got.CorporateNumber != "1000000000002" {
		t.Fatalf("法人番号が保存されていない: %q", got.CorporateNumber)
	}
	if got.FieldSources[companyfetch.FieldLocation] != companyfetch.FieldSrcHoujin {
		t.Fatalf("所在地の出所が違う: %v", got.FieldSources)
	}
}

func TestApplyCompanyInfoResult_未検証の所在地は登記で置き換える(t *testing.T) {
	company := models.Company{Location: "北海道札幌市"}
	applyCompanyInfoResult(&company, &CompanyInfoResult{
		Location:     "東京都中央区日本橋2-2-1",
		FieldSources: map[string]string{companyfetch.FieldLocation: companyfetch.FieldSrcHoujin},
	})
	if company.Location != "東京都中央区日本橋2-2-1" || company.FieldSources[companyfetch.FieldLocation] != companyfetch.FieldSrcHoujin {
		t.Fatalf("未検証の所在地が残った: loc=%q src=%v", company.Location, company.FieldSources)
	}

	kept := models.Company{Location: "企業が書いた所在地", FieldSources: map[string]string{companyfetch.FieldLocation: companyfetch.FieldSrcCompany}}
	applyCompanyInfoResult(&kept, &CompanyInfoResult{
		Location:     "東京都中央区日本橋2-2-1",
		FieldSources: map[string]string{companyfetch.FieldLocation: companyfetch.FieldSrcHoujin},
	})
	if kept.Location != "企業が書いた所在地" {
		t.Fatalf("企業の自己申告を置き換えた: %q", kept.Location)
	}
}

func TestCompanyInfoSearchPrompt_所在地をAIに聞かない(t *testing.T) {
	search, _ := buildCompanyInfoSearchPrompts("テスト社", "")
	if strings.Contains(search, "本社所在地") || strings.Contains(search, "所在地は調べ") == false {
		t.Fatalf("検索が所在地を聞いている:\n%s", search)
	}
}
