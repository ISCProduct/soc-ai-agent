package company

// SOCAIAGENT-1078: 企業ポータルの自社確認（GET /companies/:id）の応答。
// 他社・未登録の企業ユーザーは発生元が shared.ErrForbidden を返し、Controller は errors.Is で 403 にする。

import (
	"errors"
	"net/http"
	"testing"

	"Backend/internal/controllers/testsupport"
	"Backend/internal/repositories"
	companyauth "Backend/internal/services/companyauth"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCompanyPortalController_GetCompany_自社確認(t *testing.T) {
	for _, tc := range []struct {
		name   string
		expect func(sqlmock.Sqlmock)
		want   int
	}{
		{"自社なら200", func(m sqlmock.Sqlmock) {
			m.ExpectQuery("SELECT \\* FROM `company_users`").WillReturnRows(sqlmock.NewRows([]string{"id", "company_id"}).AddRow(1, 5))
		}, http.StatusOK},
		{"他社なら403", func(m sqlmock.Sqlmock) {
			m.ExpectQuery("SELECT \\* FROM `company_users`").WillReturnRows(sqlmock.NewRows([]string{"id", "company_id"}).AddRow(1, 9))
		}, http.StatusForbidden},
		{"企業ユーザーが無ければ403", func(m sqlmock.Sqlmock) {
			m.ExpectQuery("SELECT \\* FROM `company_users`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		}, http.StatusForbidden},
		{"DB障害は500", func(m sqlmock.Sqlmock) {
			m.ExpectQuery("SELECT \\* FROM `company_users`").WillReturnError(errors.New("db down"))
		}, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = sqlDB.Close() })
			db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, err)
			tc.expect(mock)
			svc := companyauth.NewCompanyUserService(repositories.NewCompanyRepository(db), repositories.NewCompanyUserRepository(db), repositories.NewCompanyUserRefreshTokenRepository(db), nil, "test-company-secret")

			c, _ := portalRequestAs(t, http.MethodGet, "/companies/5", "", 5, 1, "owner")
			c.SetParamNames("id")
			c.SetParamValues("5")
			testsupport.AssertStatus(t, NewCompanyPortalController(svc).GetCompany, c, tc.want)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
