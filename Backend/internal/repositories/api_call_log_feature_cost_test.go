package repositories

import (
	"context"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TotalCostForFeaturesSince は、指定した機能と時刻以降だけを合計する（企業クロールのバッチの費用の上限。SOCAIAGENT-656）。
func TestTotalCostForFeaturesSince(t *testing.T) {
	var captured string
	matcher := sqlmock.QueryMatcherFunc(func(expectedSQL, actualSQL string) error {
		captured = actualSQL
		return sqlmock.QueryMatcherRegexp.Match(expectedSQL, actualSQL)
	})
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewAPICallLogRepository(db)
	since := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)

	mock.ExpectQuery("SELECT COALESCE\\(SUM\\(cost_usd\\), 0\\) FROM `api_call_logs`").
		WithArgs(since, "company_search", "company_parse").
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(0.75))

	total, err := repo.TotalCostForFeaturesSince(context.Background(), since, []string{"company_search", "company_parse"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 0.75 {
		t.Errorf("total = %v, want 0.75", total)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("期待したクエリ・束縛値と一致しない: %v", err)
	}
	for _, want := range []string{"called_at >= ?", "feature IN (?,?)"} {
		if !strings.Contains(captured, want) {
			t.Errorf("%s の絞り込みが無い: %s", want, captured)
		}
	}

	// 機能が空なら問い合わせずに 0（全機能の合計にしない）
	if got, err := repo.TotalCostForFeaturesSince(context.Background(), since, nil); err != nil || got != 0 {
		t.Errorf("機能が空のとき = %v, %v", got, err)
	}
}
