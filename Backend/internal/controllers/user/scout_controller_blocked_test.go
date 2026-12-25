package user

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/middleware"

	"github.com/labstack/echo/v4"
)

func getStudentScouts(t *testing.T, svc *fakeStudentScoutService) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/user/scouts", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(10)))
	rec := httptest.NewRecorder()
	ctx := e.NewContext(req, rec)
	if err := NewStudentScoutController(svc).List(ctx); err != nil {
		e.HTTPErrorHandler(err, ctx)
	}
	return rec
}

// SOCAIAGENT-1019: 一覧はブロック中の企業を企業名つき（id と name だけ）で返す。
// 互換のため blocked_company_ids も同じ企業の ID で返す。
func TestStudentScoutController_List_ブロック中の企業を企業名つきで返す(t *testing.T) {
	cases := []struct {
		name      string
		blocked   []repository.BlockedCompany
		wantItems []map[string]any
		wantIDs   []any
	}{
		{
			name:      "ブロックなしは空配列（null にしない）",
			blocked:   nil,
			wantItems: []map[string]any{},
			wantIDs:   []any{},
		},
		{
			name: "企業名つきでブロックした順。名前が取れない企業は空文字",
			blocked: []repository.BlockedCompany{
				{ID: 12, Name: "サンプル株式会社"},
				{ID: 34, Name: ""},
			},
			wantItems: []map[string]any{
				{"id": float64(12), "name": "サンプル株式会社"},
				{"id": float64(34), "name": ""},
			},
			wantIDs: []any{float64(12), float64(34)},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := getStudentScouts(t, &fakeStudentScoutService{blocked: tc.blocked})
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var got struct {
				BlockedCompanies  []map[string]any `json:"blocked_companies"`
				BlockedCompanyIDs []any            `json:"blocked_company_ids"`
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatal(err)
			}
			if string(raw["blocked_companies"]) == "null" || string(raw["blocked_company_ids"]) == "null" {
				t.Fatalf("null を返している: %s", rec.Body.String())
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.BlockedCompanies, tc.wantItems) {
				t.Fatalf("blocked_companies=%v want %v", got.BlockedCompanies, tc.wantItems)
			}
			if !reflect.DeepEqual(got.BlockedCompanyIDs, tc.wantIDs) {
				t.Fatalf("blocked_company_ids=%v want %v", got.BlockedCompanyIDs, tc.wantIDs)
			}
		})
	}
}

// ブロック中の企業を取れなければ、ブロックが無いように見せず一覧をエラーにする。
func TestStudentScoutController_List_ブロックの取得失敗はエラー(t *testing.T) {
	rec := getStudentScouts(t, &fakeStudentScoutService{blockedErr: errors.New("db down")})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
