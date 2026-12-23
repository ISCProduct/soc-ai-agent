package repositories

import (
	"context"
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/domain/repository"
	"Backend/internal/models"
)

func newScoutRepoTestDB(t *testing.T) (*ScoutRepository, sqlmock.Sqlmock) {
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
	return NewScoutRepository(db), mock
}

// testScoutQuotas は日次・月次の上限（件数は十分に余っている想定）。
var testScoutQuotas = []repository.ScoutQuota{
	{Since: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), Limit: 50},
	{Since: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Limit: 500},
}

// expectCompanyLockAndCounts は companies 行の排他ロックのあとに、上限ごとの件数を数えることを期待する。
func expectCompanyLockAndCounts(mock sqlmock.Sqlmock, counts ...int) {
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM companies WHERE id = \\? FOR UPDATE").
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	for i, n := range counts {
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `scouts` WHERE company_id = \\? AND created_at >= \\?").
			WithArgs(1, testScoutQuotas[i].Since).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(n))
	}
}

func expectScoutSendLock(mock sqlmock.Sqlmock) {
	expectCompanyLockAndCounts(mock, 0, 0)
	mock.ExpectExec("INSERT INTO `scout_send_locks`").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT \\* FROM `scout_send_locks`.*FOR UPDATE").
		WillReturnRows(sqlmock.NewRows([]string{"company_id", "user_id"}).AddRow(1, 101))
}

// TestCreateScoutWithinCooldown_直列化してから保存する は、
// クールダウン判定と INSERT が同じトランザクションで、ロック行の FOR UPDATE より後に走ることを固定する。
// 判定だけ先に外へ出すと、同時送信の両方が履歴なしと読んで二重に保存される。
func TestCreateScoutWithinCooldown_直列化してから保存する(t *testing.T) {
	repo, mock := newScoutRepoTestDB(t)
	expectScoutSendLock(mock)
	mock.ExpectQuery("SELECT \\* FROM `scouts`.*FOR UPDATE").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec("INSERT INTO `scouts`").
		WillReturnResult(sqlmock.NewResult(7, 1))
	mock.ExpectCommit()

	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	scout := &models.Scout{
		CompanyID: 1,
		UserID:    101,
		SentBy:    9,
		Message:   "本文",
		Status:    models.ScoutStatusSent,
	}
	remaining, err := repo.CreateScoutWithinCooldown(context.Background(), scout, 24*time.Hour, now, testScoutQuotas)
	if err != nil {
		t.Fatalf("保存に失敗: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("remaining=%s", remaining)
	}
	if scout.ID != 7 {
		t.Fatalf("id=%d", scout.ID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQLが直列化されていない: %v", err)
	}
}

// TestCreateScoutWithinCooldown_クールダウン中は保存しない は、
// ロックを取ったあとの直近行が24時間未満なら INSERT せず残り時間を返すことを固定する。
func TestCreateScoutWithinCooldown_クールダウン中は保存しない(t *testing.T) {
	repo, mock := newScoutRepoTestDB(t)
	expectScoutSendLock(mock)
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	last := now.Add(-time.Hour)
	mock.ExpectQuery("SELECT \\* FROM `scouts`.*FOR UPDATE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "company_id", "user_id", "template_id", "sent_by", "message", "status", "created_at", "updated_at",
		}).AddRow(3, 1, 101, nil, 9, "前回", models.ScoutStatusSent, last, last))
	mock.ExpectCommit()

	scout := &models.Scout{
		CompanyID: 1,
		UserID:    101,
		SentBy:    9,
		Message:   "本文",
		Status:    models.ScoutStatusSent,
	}
	remaining, err := repo.CreateScoutWithinCooldown(context.Background(), scout, 24*time.Hour, now, testScoutQuotas)
	if err != nil {
		t.Fatalf("クールダウン判定に失敗: %v", err)
	}
	if remaining <= 0 || remaining > 24*time.Hour {
		t.Fatalf("remaining=%s", remaining)
	}
	if scout.ID != 0 {
		t.Fatalf("保存されている id=%d", scout.ID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("クールダウン中に INSERT した: %v", err)
	}
}

// TestCreateScoutWithinCooldown_上限に達していれば保存しない は、企業ごとの送信上限（SOCAIAGENT-694）を
// companies 行の排他ロックを取ったあと、同じトランザクションで数えて判定することを固定する。
// 判定をトランザクションの外に出すと、別々の学生への同時送信が全部上限未満と見て保存される。
func TestCreateScoutWithinCooldown_上限に達していれば保存しない(t *testing.T) {
	tests := []struct {
		name   string
		counts []int
	}{
		{"日次の上限", []int{50}},
		{"月次の上限", []int{10, 500}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newScoutRepoTestDB(t)
			expectCompanyLockAndCounts(mock, tt.counts...)
			mock.ExpectRollback()

			scout := &models.Scout{CompanyID: 1, UserID: 101, SentBy: 9, Message: "本文", Status: models.ScoutStatusSent}
			now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
			_, err := repo.CreateScoutWithinCooldown(context.Background(), scout, 24*time.Hour, now, testScoutQuotas)
			if !errors.Is(err, repository.ErrScoutQuotaExceeded) {
				t.Fatalf("want ErrScoutQuotaExceeded got %v", err)
			}
			if scout.ID != 0 {
				t.Fatalf("保存されている id=%d", scout.ID)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("上限超過なのにロック行・INSERT へ進んだ: %v", err)
			}
		})
	}
}

func TestLatestStatusByUsers_直近の状態だけ返す(t *testing.T) {
	repo, mock := newScoutRepoTestDB(t)
	mock.ExpectQuery("SELECT s.user_id, s.status FROM scouts AS s").
		WithArgs(7, 1, 2).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "status"}).
			AddRow(1, models.ScoutStatusSent).
			AddRow(2, models.ScoutStatusViewed))

	got, err := repo.LatestStatusByUsers(context.Background(), 7, []uint{1, 2})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got[1] != models.ScoutStatusSent || got[2] != models.ScoutStatusViewed {
		t.Fatalf("got %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// SOCAIAGENT-1019: ブロック中の企業は本人の分だけを、企業の列は名前だけ読んでブロックした順に返す。
// 企業の行が無い（名前が NULL）ブロックも落とさず、名前を空で返す。
func TestListBlockedCompanies_本人の分を企業名だけ読んで返す(t *testing.T) {
	repo, mock := newScoutRepoTestDB(t)
	mock.ExpectQuery("^SELECT b\\.company_id AS company_id, c\\.name AS name FROM scout_company_blocks AS b " +
		"LEFT JOIN companies AS c ON c\\.id = b\\.company_id AND c\\.deleted_at IS NULL WHERE b\\.user_id = \\? ORDER BY b\\.id ASC$").
		WithArgs(101).
		WillReturnRows(sqlmock.NewRows([]string{"company_id", "name"}).
			AddRow(12, "サンプル株式会社").
			AddRow(34, nil))

	got, err := repo.ListBlockedCompanies(context.Background(), 101)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	want := []repository.BlockedCompany{{ID: 12, Name: "サンプル株式会社"}, {ID: 34, Name: ""}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListBlockedCompanies_ブロックなしは空(t *testing.T) {
	repo, mock := newScoutRepoTestDB(t)
	mock.ExpectQuery("SELECT b\\.company_id").
		WithArgs(101).
		WillReturnRows(sqlmock.NewRows([]string{"company_id", "name"}))

	got, err := repo.ListBlockedCompanies(context.Background(), 101)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("空のスライス（nil でない）を返すべき: %#v", got)
	}
}

func TestLatestStatusByUsers_空IDはクエリしない(t *testing.T) {
	repo, mock := newScoutRepoTestDB(t)
	got, err := repo.LatestStatusByUsers(context.Background(), 7, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("want empty, got %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
