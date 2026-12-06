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

func (f *fakeHintGaps) Record(_ context.Context, name string, id *uint, _ string, _ time.Time) error {
	f.recorded = append(f.recorded, name)
	f.ids = append(f.ids, id)
	return nil
}

func (f *fakeHintGaps) ResolveByName(_ context.Context, name string, _ time.Time) error {
	f.resolved = append(f.resolved, name)
	return nil
}

func callInterviewHints(t *testing.T, companies []models.Company, ragBody string) *fakeHintGaps {
	t.Helper()
	return callInterviewHintsAs(t, 42, "架空株式会社", companies, ragBody)
}

// callInterviewHintsAs は userID の学生として面接傾向を取る（0 なら未ログイン）。
func callInterviewHintsAs(t *testing.T, userID uint, companyName string, companies []models.Company, ragBody string) *fakeHintGaps {
	t.Helper()
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompaniesFiltered", 1, 0, "", companyName, "").Return(companies, int64(len(companies)), nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ragBody))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	gaps := &fakeHintGaps{}
	ctrl := newCompanyRelationController(repo)
	ctrl.SetHintGapRecorder(gaps)
	body, _ := json.Marshal(map[string]string{"company_name": companyName, "position": "エンジニア"})
	req := httptest.NewRequest(http.MethodPost, "/api/companies/interview-hints", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if userID > 0 {
		req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, userID))
	}
	testsupport.AssertStatus(t, ctrl.GetInterviewHints, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusOK)
	return gaps
}

func TestGetInterviewHints_RecordsGapWhenNothingToShow(t *testing.T) {
	// 企業DBに無く、RAG も空 → 管理画面の一覧に載せる（企業IDは無い）
	gaps := callInterviewHints(t, nil, `{"style_tags":[],"top_questions":[]}`)
	if len(gaps.recorded) != 1 || gaps.recorded[0] != "架空株式会社" || gaps.ids[0] != nil {
		t.Fatalf("記録されるべき: %+v", gaps)
	}
	if len(gaps.resolved) != 0 {
		t.Fatalf("空なのに対応済みにした: %+v", gaps.resolved)
	}
}

func TestGetInterviewHints_ResolvesGapWhenHintsFound(t *testing.T) {
	gaps := callInterviewHints(t, nil, `{"style_tags":["論理重視"],"top_questions":[]}`)
	if len(gaps.recorded) != 0 || len(gaps.resolved) != 1 {
		t.Fatalf("傾向が出たら一覧から外すべき: %+v", gaps)
	}
}

func TestGetInterviewHints_CompanyBriefIsNotAGap(t *testing.T) {
	// 企業DBの情報（スナップショット）は画面に出るので、傾向が空でも一覧に載せない
	gaps := callInterviewHints(t, []models.Company{{ID: 7, Name: "架空株式会社", Description: "会社概要", IsActive: true}}, `{"style_tags":[],"top_questions":[]}`)
	if len(gaps.recorded) != 0 || len(gaps.resolved) != 1 {
		t.Fatalf("企業情報がある企業は一覧に載せない: %+v", gaps)
	}
}

func TestGetInterviewHints_RecordsCompanyIDForHiddenCompany(t *testing.T) {
	// 企業DBにはあるが非公開（企業情報を出せない）→ 管理者が情報取得ページへ飛べるよう企業IDを残す
	gaps := callInterviewHints(t, []models.Company{{ID: 7, Name: "架空株式会社", IsActive: false}}, `{"style_tags":[],"top_questions":[]}`)
	if len(gaps.recorded) != 1 || gaps.ids[0] == nil || *gaps.ids[0] != 7 {
		t.Fatalf("企業ID付きで記録されるべき: %+v", gaps)
	}
}

func TestGetInterviewHints_DoesNotRecordAnonymousOrTooLongNames(t *testing.T) {
	// 企業名は学生の入力。未ログインの要求と長すぎる名前は、偽の名前で一覧を埋められないよう記録しない
	if gaps := callInterviewHintsAs(t, 0, "架空株式会社", nil, `{"style_tags":[],"top_questions":[]}`); len(gaps.recorded) != 0 {
		t.Fatalf("未ログインの要求を記録した: %+v", gaps.recorded)
	}
	long := strings.Repeat("あ", 101)
	if gaps := callInterviewHintsAs(t, 42, long, nil, `{"style_tags":[],"top_questions":[]}`); len(gaps.recorded) != 0 {
		t.Fatalf("長すぎる名前を記録した: %+v", gaps.recorded)
	}
}
