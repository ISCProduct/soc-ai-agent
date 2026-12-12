package repositories_test

import (
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/repositories"
)

func newCompanyRepoTestDB(t *testing.T) (*repositories.CompanyRepository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock作成失敗: %v", err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm open失敗: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return repositories.NewCompanyRepository(db), mock
}

func TestListActiveFiltered_ByNameAndStatus(t *testing.T) {
	repo, mock := newCompanyRepoTestDB(t)

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `companies` WHERE is_active = \\? AND name LIKE \\?").
		WithArgs(true, "%ソニー%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery("SELECT id, name, industry, location, source_type, is_provisional, data_status, info_fetched_at, jobs_fetched_at, tech_fetched_at, relations_fetched_at, website_url, description, tech_stack, corporate_number, created_at, updated_at FROM `companies` WHERE is_active = \\? AND name LIKE \\?").
		WithArgs(true, "%ソニー%", 50).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "data_status", "is_active"}).
			AddRow(2, "ソニー損保", "draft", true).
			AddRow(1, "ソニー株式会社", "published", true))

	all, total, err := repo.ListActiveFiltered(50, 0, "ソニー", "", "", "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("want total=2 len=2, got total=%d len=%d", total, len(all))
	}

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `companies` WHERE is_active = \\? AND name LIKE \\? AND data_status = \\?").
		WithArgs(true, "%ソニー%", "published").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT id, name, industry, location, source_type, is_provisional, data_status, info_fetched_at, jobs_fetched_at, tech_fetched_at, relations_fetched_at, website_url, description, tech_stack, corporate_number, created_at, updated_at FROM `companies` WHERE is_active = \\? AND name LIKE \\? AND data_status = \\?").
		WithArgs(true, "%ソニー%", "published", 50).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "data_status", "is_active"}).
			AddRow(1, "ソニー株式会社", "published", true))

	published, total, err := repo.ListActiveFiltered(50, 0, "ソニー", "published", "", "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 1 || len(published) != 1 || published[0].Name != "ソニー株式会社" {
		t.Fatalf("unexpected published result: total=%d companies=%v", total, published)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestListActiveFiltered_ByIndustryAndReadiness(t *testing.T) {
	repo, mock := newCompanyRepoTestDB(t)

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `companies` WHERE is_active = \\? AND industry = \\?").
		WithArgs(true, "IT・ソフトウェア").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT id, name, industry, location, source_type, is_provisional, data_status, info_fetched_at, jobs_fetched_at, tech_fetched_at, relations_fetched_at, website_url, description, tech_stack, corporate_number, created_at, updated_at FROM `companies` WHERE is_active = \\? AND industry = \\?").
		WithArgs(true, "IT・ソフトウェア", 50).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "industry", "is_active"}).
			AddRow(1, "サンプルIT", "IT・ソフトウェア", true))

	byIndustry, total, err := repo.ListActiveFiltered(50, 0, "", "", "IT・ソフトウェア", "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 1 || len(byIndustry) != 1 {
		t.Fatalf("want total=1 len=1, got total=%d len=%d", total, len(byIndustry))
	}

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `companies` WHERE is_active = \\? AND \\(\\(industry IS NULL OR industry = ''\\)\\)").
		WithArgs(true).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT id, name, industry, location, source_type, is_provisional, data_status, info_fetched_at, jobs_fetched_at, tech_fetched_at, relations_fetched_at, website_url, description, tech_stack, corporate_number, created_at, updated_at FROM `companies` WHERE is_active = \\? AND \\(\\(industry IS NULL OR industry = ''\\)\\)").
		WithArgs(true, 50).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))

	unset, total, err := repo.ListActiveFiltered(50, 0, "", "", "__unset__", "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 0 || len(unset) != 0 {
		t.Fatalf("want empty unset, got total=%d len=%d", total, len(unset))
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// SOCAIAGENT-827: 運営が法人番号の未解決企業だけを一覧できる。
func TestListActiveFiltered_NoCorporateNumber(t *testing.T) {
	repo, mock := newCompanyRepoTestDB(t)
	cond := "corporate_number IS NULL OR corporate_number = ''"
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `companies` WHERE is_active = \\? AND \\(\\(" + cond).
		WithArgs(true).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT id, name.*corporate_number.* FROM `companies` WHERE is_active = \\? AND \\(\\("+cond).
		WithArgs(true, 50).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "corporate_number"}).AddRow(1, "未特定社", ""))

	got, total, err := repo.ListActiveFiltered(50, 0, "", "", "", "no_corporate_number", "", nil)
	if err != nil || total != 1 || len(got) != 1 {
		t.Fatalf("total=%d got=%v err=%v", total, got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
