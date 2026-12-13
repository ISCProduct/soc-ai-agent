package repositories

import (
	"context"
	"database/sql/driver"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 学習データのエクスポートの SQL を、WHERE 条件と引数まで検証する。
// 特に「AI 発話を混ぜない」(role = user)は、混ざると蒸留にあたる(プロジェクトの必須条件)ので、
// 発話を数える・取り出す SQL のすべてで固定する。

func newTrainingExportTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("sqlmock: %v", err)
		}
		_ = sqlDB.Close()
	})
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}
	return db, mock
}

var outcomeStatuses = []string{"rejected", "offered", "accepted"}

// 学習に使ってよい学生の条件（同意済み・未退会・学生ロール・非ゲスト）。学習データへ書き出すすべての問い合わせに付くこと。
// どれか1つでも欠けると、同意していない・退会した・学生でない・ゲストの面接が書き出される。
// 引数（true, "student", false）も固定し、条件の値の取り違えでも落ちるようにする。
const consentIDs = `\(SELECT tu\.id FROM users AS tu WHERE tu\.allow_training_use = \? AND tu\.withdrawn_at IS NULL AND tu\.role = \? AND tu\.is_guest = \?\)`

// interview_sessions は Table() 参照のため GORM の論理削除が効かない。学習エクスポートは conversion_funnel / scorerexport と同様に明示する。
const sessionNotDeleted = `s\.deleted_at IS NULL`

var consentArgs = []driver.Value{true, "student", false}

func withConsent(args ...driver.Value) []driver.Value {
	return append(append([]driver.Value{}, args...), consentArgs...)
}

func TestTrainingExportRepository_CountOutcomeApplications(t *testing.T) {
	db, mock := newTrainingExportTestDB(t)
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_application_statuses` WHERE status IN \\(\\?,\\?,\\?\\) AND user_id IN " + consentIDs).
		WithArgs(withConsent("rejected", "offered", "accepted")...).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(7))

	n, err := NewTrainingExportRepository(db).CountOutcomeApplications(context.Background(), outcomeStatuses)
	if err != nil || n != 7 {
		t.Fatalf("n=%d err=%v, want 7", n, err)
	}
}

func TestTrainingExportRepository_CountSessionsByStatus(t *testing.T) {
	db, mock := newTrainingExportTestDB(t)
	mock.ExpectQuery("COUNT\\(DISTINCT s.id\\) AS n.*JOIN interview_sessions AS s ON s.user_id = a.user_id AND s.company_id = a.company_id.*WHERE " + sessionNotDeleted + " AND a.status IN \\(\\?,\\?,\\?\\) AND a.user_id IN " + consentIDs + " GROUP BY .a.\\..status.").
		WithArgs(withConsent("rejected", "offered", "accepted")...).
		WillReturnRows(sqlmock.NewRows([]string{"status", "n"}).AddRow("offered", 2).AddRow("rejected", 3))

	got, err := NewTrainingExportRepository(db).CountSessionsByStatus(context.Background(), outcomeStatuses)
	if err != nil || len(got) != 2 || got["offered"] != 2 || got["rejected"] != 3 {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

func TestTrainingExportRepository_CountExportableSessions_OnlyUserUtterances(t *testing.T) {
	db, mock := newTrainingExportTestDB(t)
	// JOIN の u.role = ? に "user" が先、その後ろの WHERE に statuses が来る
	mock.ExpectQuery("JOIN interview_utterances AS u ON u.session_id = s.id AND u.role = \\?.*WHERE " + sessionNotDeleted + " AND a.status IN \\(\\?,\\?,\\?\\) AND a.user_id IN " + consentIDs).
		WithArgs(withConsent("user", "rejected", "offered", "accepted")...).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(4))

	n, err := NewTrainingExportRepository(db).CountExportableSessions(context.Background(), outcomeStatuses)
	if err != nil || n != 4 {
		t.Fatalf("n=%d err=%v, want 4", n, err)
	}
}

func TestTrainingExportRepository_CountUserUtterances_OnlyUserUtterances(t *testing.T) {
	db, mock := newTrainingExportTestDB(t)
	mock.ExpectQuery("WHERE " + sessionNotDeleted + " AND \\(a.status IN \\(\\?,\\?,\\?\\) AND u.role = \\?\\) AND a.user_id IN " + consentIDs).
		WithArgs(withConsent("rejected", "offered", "accepted", "user")...).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(30))

	n, err := NewTrainingExportRepository(db).CountUserUtterances(context.Background(), outcomeStatuses)
	if err != nil || n != 30 {
		t.Fatalf("n=%d err=%v, want 30", n, err)
	}
}

func TestTrainingExportRepository_ListOutcomeSessions(t *testing.T) {
	t.Run("limit なしは全件、id 順", func(t *testing.T) {
		db, mock := newTrainingExportTestDB(t)
		mock.ExpectQuery("SELECT s.id AS session_id, a.status AS status FROM .*JOIN user_application_statuses AS a ON s.user_id = a.user_id AND s.company_id = a.company_id.*WHERE " + sessionNotDeleted + " AND a.status IN \\(\\?,\\?,\\?\\) AND a.user_id IN " + consentIDs + " ORDER BY s.id$").
			WithArgs(withConsent("rejected", "offered", "accepted")...).
			WillReturnRows(sqlmock.NewRows([]string{"session_id", "status"}).AddRow(1, "offered").AddRow(2, "rejected"))

		got, err := NewTrainingExportRepository(db).ListOutcomeSessions(context.Background(), outcomeStatuses, 0, 0)
		if err != nil || len(got) != 2 || got[0].SessionID != 1 || got[0].Status != "offered" || got[1].SessionID != 2 {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})
	t.Run("limit つきは LIMIT を付ける", func(t *testing.T) {
		db, mock := newTrainingExportTestDB(t)
		mock.ExpectQuery("WHERE " + sessionNotDeleted + " AND a.status IN \\(\\?,\\?,\\?\\) AND a.user_id IN " + consentIDs + " ORDER BY s.id LIMIT \\?").
			WithArgs(append(withConsent("rejected", "offered", "accepted"), 5)...).
			WillReturnRows(sqlmock.NewRows([]string{"session_id", "status"}))

		got, err := NewTrainingExportRepository(db).ListOutcomeSessions(context.Background(), outcomeStatuses, 5, 0)
		if err != nil || len(got) != 0 {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})
	t.Run("offset つきは OFFSET を付ける（ページング。SOCAIAGENT-694）", func(t *testing.T) {
		db, mock := newTrainingExportTestDB(t)
		mock.ExpectQuery("WHERE " + sessionNotDeleted + " AND a.status IN \\(\\?,\\?,\\?\\) AND a.user_id IN " + consentIDs + " ORDER BY s.id LIMIT \\? OFFSET \\?").
			WithArgs(append(withConsent("rejected", "offered", "accepted"), 5, 10)...).
			WillReturnRows(sqlmock.NewRows([]string{"session_id", "status"}))

		got, err := NewTrainingExportRepository(db).ListOutcomeSessions(context.Background(), outcomeStatuses, 5, 10)
		if err != nil || len(got) != 0 {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})
}

func TestTrainingExportRepository_ListUserUtterances_OnlyUserRole(t *testing.T) {
	db, mock := newTrainingExportTestDB(t)
	mock.ExpectQuery("SELECT session_id, text FROM `interview_utterances` WHERE \\(session_id IN \\(\\?,\\?\\) AND role = \\?\\) AND session_id IN \\(SELECT s\\.id FROM interview_sessions AS s WHERE " + sessionNotDeleted + " AND s\\.user_id IN " + consentIDs + "\\) ORDER BY session_id, created_at, id").
		WithArgs(withConsent(uint(1), uint(2), "user")...).
		WillReturnRows(sqlmock.NewRows([]string{"session_id", "text"}).AddRow(1, "志望動機は…").AddRow(2, "強みは…"))

	got, err := NewTrainingExportRepository(db).ListUserUtterances(context.Background(), []uint{1, 2})
	if err != nil || len(got) != 2 || got[0].SessionID != 1 || got[0].Text != "志望動機は…" || got[1].SessionID != 2 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}
