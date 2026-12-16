package user

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/middleware"
	"Backend/internal/models"

	"github.com/labstack/echo/v4"
)

type schoolListStub struct {
	gotOrg  *uint
	schools []models.School
}

func (s *schoolListStub) List(orgID *uint, _, _ int) ([]models.School, int64, error) {
	s.gotOrg = orgID
	var out []models.School
	for _, sc := range s.schools {
		if orgID != nil && sc.OrganizationID == *orgID {
			out = append(out, sc)
		}
	}
	return out, int64(len(out)), nil
}

// SOCAIAGENT-988: プロフィールの学校の選択肢は、利用者の学園の有効な学校だけ（名前と ID）。
func TestUserSchoolsController_List(t *testing.T) {
	stub := &schoolListStub{schools: []models.School{
		{ID: 1, OrganizationID: 10, Name: "A1校", Status: models.SchoolStatusActive},
		{ID: 2, OrganizationID: 10, Name: "A2校（閉校）", Status: models.SchoolStatusDisabled},
		{ID: 3, OrganizationID: 20, Name: "B1校", Status: models.SchoolStatusActive},
	}}
	tests := []struct {
		name  string
		orgID uint
		want  []userSchool
	}{
		{"学園Aの学生には学園Aの有効な学校だけ", 10, []userSchool{{ID: 1, Name: "A1校"}}},
		{"学園Bの学生には学園Bの学校だけ", 20, []userSchool{{ID: 3, Name: "B1校"}}},
		{"学校の無い学園は空", 30, []userSchool{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/user/schools?organization_id=20", nil)
			req = req.WithContext(context.WithValue(context.Background(), middleware.OrganizationIDContextKey, tt.orgID))
			rec := httptest.NewRecorder()
			if err := NewUserSchoolsController(stub).List(echo.New().NewContext(req, rec)); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			var got struct {
				Schools []userSchool `json:"schools"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if len(got.Schools) != len(tt.want) {
				t.Fatalf("schools = %+v, want %+v", got.Schools, tt.want)
			}
			for i := range tt.want {
				if got.Schools[i] != tt.want[i] {
					t.Fatalf("schools = %+v, want %+v", got.Schools, tt.want)
				}
			}
		})
	}
}

func TestUserSchoolsController_ListWithoutOrganization(t *testing.T) {
	rec := httptest.NewRecorder()
	ctx := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/api/user/schools", nil), rec)
	if err := NewUserSchoolsController(&schoolListStub{}).List(ctx); err == nil {
		t.Fatal("学園の分からない要求は拒否する")
	}
}
