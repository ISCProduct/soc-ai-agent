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

const hintGapUpdateSQL = `UPDATE interview_hint_gaps\s+SET miss_count = miss_count \+ 1, company_id = COALESCE\(\?, company_id\), position = \?, last_seen_at = \?, resolved_at = NULL\s+WHERE company_name = \?`

func expectHintGapCounts(mock sqlmock.Sqlmock, open, mine int) {
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `interview_hint_gaps` WHERE resolved_at IS NULL$").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(open))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `interview_hint_gaps` WHERE resolved_at IS NULL AND reporter_user_id = \\?").
		WithArgs(42).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(mine))
}

func TestInterviewHintGapRepository_RecordReopensExistingRow(t *testing.T) {
	repo, mock := newHintGapRepoTest(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	id := uint(7)
	// 既にある企業名は回数を足し、対応済みでも一覧へ戻す（上限に達していても）。企業IDも入れる
	mock.ExpectExec(hintGapUpdateSQL).WithArgs(&id, "エンジニア", at, "架空株式会社").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repo.Record(context.Background(), "架空株式会社", &id, "エンジニア", 42, at); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInterviewHintGapRepository_RecordInsertsNewName(t *testing.T) {
	repo, mock := newHintGapRepoTest(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	long := strings.Repeat("あ", 300)
	name := strings.Repeat("あ", 191) // 企業名は列の長さで切る
	mock.ExpectExec(hintGapUpdateSQL).WithArgs(nil, "", at, name).WillReturnResult(sqlmock.NewResult(0, 0))
	expectHintGapCounts(mock, 3, 1)
	mock.ExpectExec(`(?s)INSERT INTO interview_hint_gaps .*reporter_user_id.*ON DUPLICATE KEY UPDATE.*resolved_at = NULL`).
		WithArgs(name, nil, "", 42, at, at).WillReturnResult(sqlmock.NewResult(1, 1))
	if err := repo.Record(context.Background(), long, nil, "", 42, at); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInterviewHintGapRepository_RecordSkipsNewNameOverLimits(t *testing.T) {
	// 偽の名前で一覧を埋められないよう、全体の上限か、1人あたりの上限に達したら新しい名前は足さない
	for _, tc := range []struct {
		name       string
		open, mine int
	}{
		{"全体の上限", maxOpenHintGaps, 0},
		{"1人あたりの上限", 10, maxOpenHintGapsPerReporter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, mock := newHintGapRepoTest(t)
			at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
			mock.ExpectExec(hintGapUpdateSQL).WithArgs(nil, "", at, "架空株式会社").WillReturnResult(sqlmock.NewResult(0, 0))
			expectHintGapCounts(mock, tc.open, tc.mine)
			if err := repo.Record(context.Background(), "架空株式会社", nil, "", 42, at); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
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
