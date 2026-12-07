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

func newHintGapRepoTest(t *testing.T) (*InterviewHintGapRepository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock作成失敗: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("gorm作成失敗: %v", err)
	}
	return NewInterviewHintGapRepository(db), mock
}

func TestInterviewHintGapRepository_RecordUpsertsAndReopens(t *testing.T) {
	repo, mock := newHintGapRepoTest(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	long := strings.Repeat("あ", 300)
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `interview_hint_gaps` WHERE resolved_at IS NULL").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	// 同じ企業は1行にまとめて回数を足し、対応済みでも一覧へ戻す。企業名は列の長さで切る
	mock.ExpectExec(`(?s)INSERT INTO interview_hint_gaps .*ON DUPLICATE KEY UPDATE.*miss_count = miss_count \+ 1.*resolved_at = NULL`).
		WithArgs(strings.Repeat("あ", 191), nil, "エンジニア", at, at).
		WillReturnResult(sqlmock.NewResult(1, 1))
	if err := repo.Record(context.Background(), long, nil, "エンジニア", at); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInterviewHintGapRepository_ResolveOnlyOpenRows(t *testing.T) {
	repo, mock := newHintGapRepoTest(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `interview_hint_gaps` SET `resolved_at`=\\? WHERE id = \\? AND resolved_at IS NULL").
		WithArgs(at, 5).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	ok, err := repo.Resolve(context.Background(), 5, at)
	if err != nil || ok {
		t.Fatalf("対応済みの行は更新しない: ok=%v err=%v", ok, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInterviewHintGapRepository_RecordDoesNotAddNamesWhenFull(t *testing.T) {
	repo, mock := newHintGapRepoTest(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	// 未対応が上限に達したら新しい名前は足さず、既にある行の回数だけ更新する
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `interview_hint_gaps` WHERE resolved_at IS NULL").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(maxOpenHintGaps))
	// 企業DBに後から登録された企業なら、既存の行に企業IDも入れる
	id := uint(7)
	mock.ExpectExec(`UPDATE interview_hint_gaps SET miss_count = miss_count \+ 1, company_id = COALESCE\(\?, company_id\), last_seen_at = \? WHERE company_name = \?`).
		WithArgs(&id, at, "架空株式会社").WillReturnResult(sqlmock.NewResult(0, 0))
	if err := repo.Record(context.Background(), "架空株式会社", &id, "", at); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
