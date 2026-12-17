package routes_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/domain/repository"
	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/routes"
	"Backend/internal/services/company"
	"Backend/internal/services/school"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/labstack/echo/v4"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

type resendEntryRepo struct {
	repository.CompanyEntryRepository
	called bool
}

type failingResendSchoolRepo struct{ *fakeSchoolRepo }

func (r *failingResendSchoolRepo) ListSchoolsForAdmin(uint) ([]models.School, error) {
	return nil, errors.New("school lookup failed")
}

func (r *resendEntryRepo) FindSubmission(uint) (*models.CompanyEntrySubmission, error) {
	r.called = true
	return nil, repository.ErrNotFound
}

func TestCompanyEntryResendRoute_Authorization(t *testing.T) {
	for _, tc := range []struct {
		name                                        string
		admin, staff, assigned, authenticated, fail bool
		want                                        int
		wantCalled                                  bool
	}{
		{"未認証", false, false, false, false, false, http.StatusUnauthorized, false},
		{"学生", false, false, false, true, false, http.StatusForbidden, false},
		{"職員", false, true, true, true, false, http.StatusForbidden, false},
		{"担当校なし職員", false, true, false, true, false, http.StatusForbidden, false},
		{"担当校付き管理者", true, false, true, true, false, http.StatusForbidden, false},
		{"担当校取得失敗", true, false, false, true, true, http.StatusInternalServerError, false},
		{"システム管理者", true, false, false, true, false, http.StatusNotFound, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			gormDB, err := gorm.Open(mysql.New(mysql.Config{Conn: db, SkipInitializeWithVersion: true}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			const id uint = 42
			const email = "admin@example.test"
			if tc.authenticated {
				role := ""
				if tc.staff {
					role = "staff"
				}
				mock.ExpectQuery("SELECT \\* FROM `users` WHERE email = \\?").WithArgs(email, 1).
					WillReturnRows(sqlmock.NewRows([]string{"id", "email", "is_admin", "role"}).AddRow(id, email, tc.admin, role))
			}
			assigned := map[uint][]models.School{}
			if tc.assigned {
				assigned[id] = []models.School{{ID: 5}}
			}
			repo := &resendEntryRepo{}
			controller := companycontrollers.NewCompanyEntryController(company.NewCompanyEntryService(repo, nil, nil, nil))
			e := echo.New()
			var schoolRepo repository.SchoolRepository = &fakeSchoolRepo{assigned: assigned}
			if tc.fail {
				schoolRepo = &failingResendSchoolRepo{&fakeSchoolRepo{assigned: assigned}}
			}
			routes.SetupCompanyEntryResendRoute(e.Group("/api"), controller, repositories.NewUserRepository(gormDB), school.NewSchoolService(schoolRepo, nil), classificationAdminSecret)
			req := httptest.NewRequest(http.MethodPost, "/api/admin/company-entry-submissions/1/resend-email", nil)
			if tc.authenticated {
				req.Header.Set("X-Admin-Email", email)
				req.Header.Set("X-Admin-Token", middleware.GenerateAdminToken(id, email, classificationAdminSecret))
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.want || repo.called != tc.wantCalled {
				t.Fatalf("status=%d, repository called=%v; want %d, %v", rec.Code, repo.called, tc.want, tc.wantCalled)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
