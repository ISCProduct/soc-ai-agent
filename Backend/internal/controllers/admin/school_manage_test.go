package admin_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/school"

	"github.com/go-sql-driver/mysql"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/mock"
)

// SOCAIAGENT-984: システム管理者が学校を登録・名前変更・学園で絞り込みできること。
// 権限（platform 専用）はルートの分類テスト（admin_routes_classification_test.go）で固定する。

func newSchoolJSONCtx(method, target, body string, idParam string) (echo.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	ctx := testsupport.NewCtx(testsupport.WithAdminUserID(req, 1), rec)
	if idParam != "" {
		ctx.SetParamNames("id")
		ctx.SetParamValues(idParam)
	}
	return ctx, rec
}

func TestAdminSchoolController_Update(t *testing.T) {
	dup := &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}
	cases := []struct {
		name      string
		id        string
		body      string
		found     *models.School
		updateErr error
		wantCode  int
		wantMsg   string
	}{
		{name: "名前だけ変わる（organization_id・status は無視）", id: "3", body: `{"name":" 新名 ","organization_id":99,"status":"inactive"}`,
			found: &models.School{ID: 3, OrganizationID: 7, Name: "旧名", Status: models.SchoolStatusActive}, wantCode: http.StatusOK},
		{name: "名前が空", id: "3", body: `{"name":"  "}`, wantCode: http.StatusBadRequest, wantMsg: "学校名を入力してください"},
		{name: "名前が長すぎ", id: "3", body: `{"name":"` + strings.Repeat("あ", 256) + `"}`, wantCode: http.StatusBadRequest, wantMsg: "255文字"},
		{name: "本文が JSON でない", id: "3", body: `{`, wantCode: http.StatusBadRequest},
		{name: "id が不正", id: "abc", body: `{"name":"a"}`, wantCode: http.StatusBadRequest},
		{name: "学校が無い", id: "3", body: `{"name":"a"}`, wantCode: http.StatusNotFound},
		{name: "同じ学園に同名校", id: "3", body: `{"name":"a"}`, found: &models.School{ID: 3, OrganizationID: 7},
			updateErr: dup, wantCode: http.StatusConflict, wantMsg: "この学園には同じ名前の学校がすでにあります"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.SchoolRepositoryMock{}
			repo.On("FindByID", uint(3)).Return(tc.found, nil).Maybe()
			repo.On("Update", mock.Anything).Return(tc.updateErr).Maybe()
			repo.On("WithOrganizationLock", mock.Anything).Return(nil).Maybe()
			repo.On("ListNamesByOrganization", mock.Anything).Return([]models.School{}, nil).Maybe()
			ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
			ctx, rec := newSchoolJSONCtx(http.MethodPut, "/api/admin/schools/"+tc.id, tc.body, tc.id)

			testsupport.AssertStatus(t, ctrl.Update, ctx, tc.wantCode)
			if tc.wantMsg != "" && !strings.Contains(rec.Body.String(), tc.wantMsg) {
				t.Errorf("body = %s, want contains %q", rec.Body.String(), tc.wantMsg)
			}
			if tc.wantCode == http.StatusOK {
				var got models.School
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if got.Name != "新名" || got.OrganizationID != 7 || got.Status != models.SchoolStatusActive {
					t.Errorf("got %+v, want name=新名 org=7 status=active", got)
				}
			}
		})
	}
}

func TestAdminSchoolController_Create_Errors(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		createErr error
		wantCode  int
		wantMsg   string
	}{
		{name: "登録できる", body: `{"organization_id":7,"name":"学校"}`, wantCode: http.StatusCreated},
		{name: "存在しない学園", body: `{"organization_id":7,"name":"学校"}`,
			createErr: &mysql.MySQLError{Number: 1452}, wantCode: http.StatusNotFound, wantMsg: "学園が見つかりません"},
		{name: "同じ学園に同名校", body: `{"organization_id":7,"name":"学校"}`,
			createErr: &mysql.MySQLError{Number: 1062}, wantCode: http.StatusConflict, wantMsg: "この学園には同じ名前の学校がすでにあります"},
		{name: "名前が長すぎ", body: `{"organization_id":7,"name":"` + strings.Repeat("a", 256) + `"}`, wantCode: http.StatusBadRequest},
		{name: "学園の指定なし", body: `{"name":"学校"}`, wantCode: http.StatusBadRequest, wantMsg: "学園を指定してください"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.SchoolRepositoryMock{}
			repo.On("Create", mock.Anything).Return(tc.createErr).Maybe()
			repo.On("WithOrganizationLock", mock.Anything).Return(nil).Maybe()
			repo.On("ListNamesByOrganization", mock.Anything).Return([]models.School{}, nil).Maybe()
			ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
			ctx, rec := newSchoolJSONCtx(http.MethodPost, "/api/admin/schools", tc.body, "")

			testsupport.AssertStatus(t, ctrl.Create, ctx, tc.wantCode)
			if tc.wantMsg != "" && !strings.Contains(rec.Body.String(), tc.wantMsg) {
				t.Errorf("body = %s, want contains %q", rec.Body.String(), tc.wantMsg)
			}
		})
	}
}

func TestAdminSchoolController_List_OrganizationFilter(t *testing.T) {
	isNil := mock.MatchedBy(func(p *uint) bool { return p == nil })
	isSeven := mock.MatchedBy(func(p *uint) bool { return p != nil && *p == 7 })
	cases := []struct {
		name     string
		query    string
		orgArg   any
		wantCode int
	}{
		{name: "指定なしは全件", query: "", orgArg: isNil, wantCode: http.StatusOK},
		{name: "学園で絞る", query: "?organization_id=7&limit=10", orgArg: isSeven, wantCode: http.StatusOK},
		{name: "数値でない", query: "?organization_id=abc", wantCode: http.StatusBadRequest},
		{name: "0", query: "?organization_id=0", wantCode: http.StatusBadRequest},
		{name: "負数", query: "?organization_id=-1", wantCode: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.SchoolRepositoryMock{}
			if tc.orgArg != nil {
				repo.On("List", tc.orgArg, mock.Anything, 0).Return([]models.School{{ID: 3, OrganizationID: 7}}, int64(1), nil)
				repo.On("SAMLStatuses", []uint{3}).Return(map[uint]string{3: models.SAMLStatusTesting}, nil)
			}
			ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
			ctx, rec := newSchoolJSONCtx(http.MethodGet, "/api/admin/schools"+tc.query, "", "")

			testsupport.AssertStatus(t, ctrl.List, ctx, tc.wantCode)
			if tc.orgArg == nil {
				repo.AssertNotCalled(t, "List", mock.Anything, mock.Anything, mock.Anything)
				return
			}
			repo.AssertExpectations(t)
			// D3: 各学校に SAML の状態を付ける
			if !strings.Contains(rec.Body.String(), `"saml_status":"testing"`) {
				t.Errorf("body = %s, want saml_status=testing", rec.Body.String())
			}
		})
	}
}
