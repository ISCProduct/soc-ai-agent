package repositories_test

// CompanyRelationRepository の資本/ビジネス Upsert テスト（Issue #572）
// 実行: cd Backend && go test ./test/repositories/ -run TestCompanyRelation -v

import (
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

func newRelationRepoTestDB(t *testing.T) (*repositories.CompanyRelationRepository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock作成失敗: %v", err)
	}
	dialector := mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	})
	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm open失敗: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return repositories.NewCompanyRelationRepository(db), mock
}

func TestUpsertCapitalRelation_CreatesWithParentChild(t *testing.T) {
	repo, mock := newRelationRepoTestDB(t)

	mock.ExpectQuery("SELECT .* FROM `company_relations`").
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `company_relations`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	ratio := 100.0
	if err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", &ratio, "完全子会社"); err != nil {
		t.Fatalf("UpsertCapitalRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
}

func TestUpsertBusinessRelation_CreatesWithFromTo(t *testing.T) {
	repo, mock := newRelationRepoTestDB(t)

	mock.ExpectQuery("SELECT .* FROM `company_relations`").
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `company_relations`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := repo.UpsertBusinessRelation(1, 2, "business_partner", "業務提携"); err != nil {
		t.Fatalf("UpsertBusinessRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
}

func TestIsCapitalRelationType(t *testing.T) {
	if !models.IsCapitalRelationType("capital_subsidiary") {
		t.Fatal("expected capital_subsidiary to be capital")
	}
	if models.IsCapitalRelationType("business_partner") {
		t.Fatal("expected business_partner not to be capital")
	}
}

// newRelationRepoCaptureDB は sqlmock の DB に加え、INSERT/UPDATE で書き込まれる関係の値を記録する。
func newRelationRepoCaptureDB(t *testing.T) (*repositories.CompanyRelationRepository, sqlmock.Sqlmock, *[]models.CompanyRelation) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock作成失敗: %v", err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("gorm open失敗: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	written := &[]models.CompanyRelation{}
	capture := func(tx *gorm.DB) {
		if r, ok := tx.Statement.Dest.(*models.CompanyRelation); ok {
			*written = append(*written, *r)
		}
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:capture_create", capture); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test:capture_update", capture); err != nil {
		t.Fatal(err)
	}
	return repositories.NewCompanyRelationRepository(db), mock, written
}

// existingCapitalRow は SELECT が返す既存の資本関係（比率 45、説明「原文」）。
func existingCapitalRow(sourceURL, verificationStatus, dataImportID, description string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "parent_id", "child_id", "relation_type", "ratio", "description",
		"source_type", "source_url", "verification_status", "data_import_id", "is_active"}).
		AddRow(10, 1, 2, "capital_subsidiary", 45.0, description, "legacy", sourceURL, verificationStatus, dataImportID, true)
}

func ptrFloat(v float64) *float64 { return &v }

// SOCAIAGENT-1000: 比率の分からない新しい関係は NULL のまま作る。
func TestUpsertCapitalRelation_CreatesWithNilRatio(t *testing.T) {
	repo, mock, written := newRelationRepoCaptureDB(t)
	mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", nil, ""); err != nil {
		t.Fatalf("UpsertCapitalRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
	if len(*written) != 1 || (*written)[0].Ratio != nil {
		t.Fatalf("比率は NULL で作る: %+v", *written)
	}
}

// SOCAIAGENT-1000: 出典の無い既存行は更新するが、渡された比率が nil なら既存の比率を消さない。
func TestUpsertCapitalRelation_UpdatesLegacyRow(t *testing.T) {
	tests := []struct {
		name      string
		ratio     *float64
		wantRatio float64
	}{
		{"比率が nil なら既存の比率を残す", nil, 45},
		{"比率があれば置き換える", ptrFloat(60), 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock, written := newRelationRepoCaptureDB(t)
			mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(existingCapitalRow("", "legacy", "", "原文"))
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			if err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", tt.ratio, "AIの説明"); err != nil {
				t.Fatalf("UpsertCapitalRelation failed: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
			if len(*written) != 1 {
				t.Fatalf("UPDATE が 1 回ではない: %d", len(*written))
			}
			got := (*written)[0]
			if got.Ratio == nil || *got.Ratio != tt.wantRatio {
				t.Errorf("ratio = %v, want %v", got.Ratio, tt.wantRatio)
			}
			if got.Description != "AIの説明" {
				t.Errorf("description = %q, want %q", got.Description, "AIの説明")
			}
		})
	}
}

// SOCAIAGENT-1000: 確認済み・出典つき・取込・シードの行は、AI 取得で比率も説明も書き換えない。
func TestUpsertCapitalRelation_KeepsConfirmedRow(t *testing.T) {
	tests := []struct {
		name               string
		sourceURL          string
		verificationStatus string
		dataImportID       string
		description        string
	}{
		{"確認済み", "", "verified", "", "原文"},
		{"取込の行", "", "legacy", "imp-1", "原文"},
		{"出典 URL つき", "https://example.com/a.pdf", "legacy", "", "原文"},
		{"シードの行", "", "legacy", "", "有価証券報告書に記載" + models.FactRelationDescSuffix},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock, written := newRelationRepoCaptureDB(t)
			mock.ExpectQuery("SELECT .* FROM `company_relations`").
				WillReturnRows(existingCapitalRow(tt.sourceURL, tt.verificationStatus, tt.dataImportID, tt.description))

			if err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", ptrFloat(100), "AIの説明"); err != nil {
				t.Fatalf("UpsertCapitalRelation failed: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
			if len(*written) != 0 {
				t.Errorf("確認済みの行を書き換えた: %+v", *written)
			}
		})
	}
}
