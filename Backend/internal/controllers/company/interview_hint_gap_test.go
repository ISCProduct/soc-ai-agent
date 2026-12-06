package company_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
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
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompaniesFiltered", 1, 0, "", "架空株式会社", "").Return(companies, int64(len(companies)), nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ragBody))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	gaps := &fakeHintGaps{}
	ctrl := newCompanyRelationController(repo)
	ctrl.SetHintGapRecorder(gaps)
	req := httptest.NewRequest(http.MethodPost, "/api/companies/interview-hints", strings.NewReader(`{"company_name":"架空株式会社","position":"エンジニア"}`))
	req.Header.Set("Content-Type", "application/json")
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
