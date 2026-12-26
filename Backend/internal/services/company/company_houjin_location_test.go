package company

import (
	"context"
	"errors"
	"testing"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"Backend/internal/services/houjinbangou"
)

type fakeHoujin struct {
	enabled bool
	corp    *houjinbangou.Corporation
	err     error
	calls   int
}

func (f *fakeHoujin) Enabled() bool { return f.enabled }
func (f *fakeHoujin) FindByNumber(context.Context, string) (*houjinbangou.Corporation, error) {
	f.calls++
	return f.corp, f.err
}
func (f *fakeHoujin) ResolveCorporateNumber(context.Context, string, string) (*houjinbangou.Corporation, error) {
	return nil, f.err
}

// gBiz 所在地が無い企業だけ法人番号 API で埋める（SOCAIAGENT-825）。合成データのみ。
func TestFillLocationFromHoujin(t *testing.T) {
	corp := &houjinbangou.Corporation{PrefectureName: "東京都", CityName: "千代田区", StreetNumber: "テスト1-1"}
	tests := []struct {
		name      string
		number    string
		result    CompanyInfoResult
		h         *fakeHoujin
		wantLoc   string
		wantSrc   string
		wantCalls int
	}{
		{"gBiz所在地あり -> 登記で置き換える", "1234567890123",
			CompanyInfoResult{Location: "大阪府（gBiz）", FieldSources: map[string]string{"location": "gbizinfo"}},
			&fakeHoujin{enabled: true, corp: corp}, "東京都千代田区テスト1-1", "houjin_bangou", 1},
		{"gBiz無し+法人番号あり -> 法人番号API", "1234567890123",
			CompanyInfoResult{}, &fakeHoujin{enabled: true, corp: corp}, "東京都千代田区テスト1-1", "houjin_bangou", 1},
		{"法人番号無し -> 空", "", CompanyInfoResult{}, &fakeHoujin{enabled: true, corp: corp}, "", "", 0},
		{"APP_ID無し -> 空", "1234567890123", CompanyInfoResult{}, &fakeHoujin{enabled: false, corp: corp}, "", "", 0},
		{"該当なし -> 空", "1234567890123", CompanyInfoResult{}, &fakeHoujin{enabled: true}, "", "", 1},
		{"API失敗 -> 空", "1234567890123", CompanyInfoResult{}, &fakeHoujin{enabled: true, err: errors.New("x")}, "", "", 1},
		{"閉鎖法人 -> 空", "1234567890123", CompanyInfoResult{},
			&fakeHoujin{enabled: true, corp: &houjinbangou.Corporation{PrefectureName: "東京都", CloseDate: "2020-01-01"}}, "", "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &CompanyInfoFetcher{houjin: tt.h}
			f.fillLocationFromHoujin(context.Background(), &models.Company{CorporateNumber: tt.number}, &tt.result)
			if tt.result.Location != tt.wantLoc || tt.result.FieldSources[companyfetch.FieldLocation] != tt.wantSrc || tt.h.calls != tt.wantCalls {
				t.Errorf("loc=%q src=%v calls=%d", tt.result.Location, tt.result.FieldSources, tt.h.calls)
			}
		})
	}
	t.Run("未注入でも落ちない", func(t *testing.T) {
		r := CompanyInfoResult{}
		(&CompanyInfoFetcher{}).fillLocationFromHoujin(context.Background(), &models.Company{CorporateNumber: "1"}, &r)
		if r.Location != "" {
			t.Error("入った")
		}
	})
	t.Run("AI所在地は依然入らない", func(t *testing.T) {
		base := CompanyInfoResult{}
		mergeCompanyInfoFrom(&base, &CompanyInfoResult{Location: "AI推定"}, companyfetch.FieldSrcAI)
		if base.Location != "" {
			t.Errorf("AIが入った: %q", base.Location)
		}
	})
}
