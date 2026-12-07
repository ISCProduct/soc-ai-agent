package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
)

type fakeHintGapStore struct {
	gaps     []models.InterviewHintGap
	resolved []uint
}

func (f *fakeHintGapStore) ListOpen(context.Context, int) ([]models.InterviewHintGap, error) {
	return f.gaps, nil
}

func (f *fakeHintGapStore) Resolve(_ context.Context, id uint, _ time.Time) (bool, error) {
	for _, g := range f.gaps {
		if g.ID == id {
			f.resolved = append(f.resolved, id)
			return true, nil
		}
	}
	return false, nil
}

func TestAdminCompanyController_InterviewHintGaps(t *testing.T) {
	store := &fakeHintGapStore{gaps: []models.InterviewHintGap{{ID: 3, CompanyName: "架空株式会社", MissCount: 2}}}
	ctrl := newAdminCompanyController(&mocks.CompanyRepositoryMock{}, nil)
	ctrl.SetHintGapStore(store)

	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.ListInterviewHintGaps, testsupport.NewCtx(httptest.NewRequest(http.MethodGet, "/api/admin/interview-hint-gaps", nil), rec), http.StatusOK)
	var body struct {
		Gaps []models.InterviewHintGap `json:"gaps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Gaps) != 1 || body.Gaps[0].CompanyName != "架空株式会社" {
		t.Fatalf("一覧が返らない: %s", rec.Body.String())
	}

	for _, tc := range []struct {
		id     string
		status int
	}{{"3", http.StatusNoContent}, {"9", http.StatusNotFound}, {"x", http.StatusBadRequest}} {
		c := testsupport.NewCtx(httptest.NewRequest(http.MethodPatch, "/", nil), httptest.NewRecorder())
		c.SetParamNames("id")
		c.SetParamValues(tc.id)
		testsupport.AssertStatus(t, ctrl.ResolveInterviewHintGap, c, tc.status)
	}
	if len(store.resolved) != 1 || store.resolved[0] != 3 {
		t.Fatalf("対応済みにした行: %v", store.resolved)
	}
}
