package company_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/middleware"
	"Backend/internal/models"
)

// fakeHintGaps は面接傾向を出せなかった企業の記録を覚えておく。
type fakeHintGaps struct {
	recorded []string
	ids      []*uint
	resolved []string
}

func (f *fakeHintGaps) Record(_ context.Context, name string, id *uint, _ string, _ uint, _ time.Time) error {
	f.recorded = append(f.recorded, name)
	f.ids = append(f.ids, id)
	return nil
}

func (f *fakeHintGaps) ResolveByName(_ context.Context, name string, _ time.Time) error {
	f.resolved = append(f.resolved, name)
	return nil
}

func hintsRequest(t *testing.T, path, companyName string, userID uint) *http.Request {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"company_name": companyName, "position": "エンジニア"})
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if userID > 0 {
		req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, userID))
	}
	return req
}

func callInterviewHints(t *testing.T, companies []models.Company, ragBody string) *fakeHintGaps {
	t.Helper()
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompaniesFiltered", 20, 0, "", "架空株式会社", "").Return(companies, int64(len(companies)), nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ragBody))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	gaps := &fakeHintGaps{}
	ctrl := newCompanyRelationController(repo)
	ctrl.SetHintGapRecorder(gaps)
	req := hintsRequest(t, "/api/companies/interview-hints", "架空株式会社", 42)
	testsupport.AssertStatus(t, ctrl.GetInterviewHints, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusOK)
	return gaps
}

func TestGetInterviewHints_NeverRecordsButResolvesWhenShown(t *testing.T) {
	visible := models.Company{ID: 7, Name: "架空株式会社", Description: "会社概要", IsActive: true}
	other := models.Company{ID: 8, Name: "架空株式会社ホールディングス", Description: "別企業", IsActive: true}
	for _, tc := range []struct {
		name      string
		companies []models.Company
		rag       string
		resolved  bool
	}{
		// 入力途中の企業名でも呼ばれるので、ここでは決して記録しない
		{"傾向も企業情報も無い", nil, `{"style_tags":[],"top_questions":[]}`, false},
		{"傾向が出た", nil, `{"style_tags":["論理重視"],"top_questions":[]}`, true},
		{"その企業自身の企業情報が出た", []models.Company{visible}, `{"style_tags":[],"top_questions":[]}`, true},
		// 部分一致で見つかった別企業の情報は、この企業の情報ではない
		{"別企業の企業情報だけ", []models.Company{other}, `{"style_tags":[],"top_questions":[]}`, false},
		// 部分一致の候補の2件目に完全一致の企業がいれば、そちらを使う
		{"完全一致の企業が2件目", []models.Company{other, visible}, `{"style_tags":[],"top_questions":[]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gaps := callInterviewHints(t, tc.companies, tc.rag)
			if len(gaps.recorded) != 0 {
				t.Fatalf("面接傾向の取得では記録しない: %+v", gaps.recorded)
			}
			if (len(gaps.resolved) == 1) != tc.resolved {
				t.Fatalf("解消=%v のはず: %+v", tc.resolved, gaps.resolved)
			}
		})
	}
}

func reportHintGap(t *testing.T, userID uint, companyName string, companies []models.Company, want int) *fakeHintGaps {
	t.Helper()
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompaniesFiltered", 20, 0, "", companyName, "").Return(companies, int64(len(companies)), nil).Maybe()
	gaps := &fakeHintGaps{}
	ctrl := newCompanyRelationController(repo)
	ctrl.SetHintGapRecorder(gaps)
	req := hintsRequest(t, "/api/companies/interview-hints/missing", companyName, userID)
	testsupport.AssertStatus(t, ctrl.ReportInterviewHintGap, testsupport.NewCtx(req, httptest.NewRecorder()), want)
	return gaps
}

func TestReportInterviewHintGap(t *testing.T) {
	// 企業DBに無い企業 → 企業IDなしで記録する
	if gaps := reportHintGap(t, 42, "架空株式会社", nil, http.StatusNoContent); len(gaps.recorded) != 1 || gaps.ids[0] != nil {
		t.Fatalf("記録されるべき: %+v", gaps)
	}
	// 企業DBにあるが情報を出せない（未公開のゲスト登録）→ 情報取得ページへ飛べるよう企業IDを残す
	hidden := models.Company{ID: 7, Name: "架空株式会社", IsActive: true, IsGuestEntry: true, DataStatus: "draft"}
	if gaps := reportHintGap(t, 42, "架空株式会社", []models.Company{hidden}, http.StatusNoContent); len(gaps.recorded) != 1 || gaps.ids[0] == nil || *gaps.ids[0] != 7 {
		t.Fatalf("企業ID付きで記録されるべき: %+v", gaps)
	}
	// 部分一致の別企業のIDは使わない
	other := models.Company{ID: 8, Name: "架空株式会社ホールディングス", IsActive: true, IsGuestEntry: true}
	if gaps := reportHintGap(t, 42, "架空株式会社", []models.Company{other}, http.StatusNoContent); len(gaps.recorded) != 1 || gaps.ids[0] != nil {
		t.Fatalf("別企業のIDを使った: %+v", gaps)
	}
	// その企業自身の情報があるなら不足ではない
	visible := models.Company{ID: 7, Name: "架空株式会社", Description: "会社概要", IsActive: true}
	if gaps := reportHintGap(t, 42, "架空株式会社", []models.Company{visible}, http.StatusNoContent); len(gaps.recorded) != 0 {
		t.Fatalf("情報がある企業を記録した: %+v", gaps.recorded)
	}
}

func TestReportInterviewHintGap_RejectsAnonymousAndTooLongNames(t *testing.T) {
	// 企業名は学生の入力。偽の名前で一覧を埋められないよう、未ログインと長すぎる名前は受け付けない
	if gaps := reportHintGap(t, 0, "架空株式会社", nil, http.StatusUnauthorized); len(gaps.recorded) != 0 {
		t.Fatalf("未ログインの要求を記録した: %+v", gaps.recorded)
	}
	if gaps := reportHintGap(t, 42, strings.Repeat("あ", 101), nil, http.StatusBadRequest); len(gaps.recorded) != 0 {
		t.Fatalf("長すぎる名前を記録した: %+v", gaps.recorded)
	}
}

// 完全一致の企業が無いとき、部分一致の別企業の概要を RAG にも応答にも渡さない（SOCAIAGENT-1080）。
func TestGetInterviewHints_SendsBriefOnlyForExactMatch(t *testing.T) {
	visible := models.Company{ID: 7, Name: "架空株式会社", Description: "会社概要", IsActive: true}
	other := models.Company{ID: 8, Name: "架空株式会社ホールディングス", Description: "別企業", IsActive: true}
	for _, tc := range []struct {
		name      string
		companies []models.Company
		wantBrief bool
	}{
		{"完全一致あり", []models.Company{visible}, true},
		{"部分一致の別企業だけ", []models.Company{other}, false},
		{"該当なし", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.CompanyRelationQueryRepositoryMock{}
			repo.On("GetCompaniesFiltered", 20, 0, "", "架空株式会社", "").Return(tc.companies, int64(len(tc.companies)), nil)
			var sent map[string]string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&sent)
				_, _ = w.Write([]byte(`{"style_tags":[],"top_questions":[]}`))
			}))
			t.Cleanup(srv.Close)
			t.Setenv("RAG_REVIEW_URL", srv.URL)

			ctrl := newCompanyRelationController(repo)
			rec := httptest.NewRecorder()
			req := hintsRequest(t, "/api/companies/interview-hints", "架空株式会社", 42)
			testsupport.AssertStatus(t, ctrl.GetInterviewHints, testsupport.NewCtx(req, rec), http.StatusOK)
			var out struct {
				CompanyBrief string `json:"company_brief"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if got := sent["company_context"] != ""; got != tc.wantBrief {
				t.Fatalf("RAG への company_context: 期待 %v, 実際 %q", tc.wantBrief, sent["company_context"])
			}
			if got := out.CompanyBrief != ""; got != tc.wantBrief {
				t.Fatalf("応答の company_brief: 期待 %v, 実際 %q", tc.wantBrief, out.CompanyBrief)
			}
		})
	}
}
