package repositories_test

import (
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/repositories"
)

func newOrderTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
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
	return db, mock
}

// TestListQueriesHaveUniqueOrder は、OFFSET でページ送りする一覧の並び順が一意であることを、
// 発行する SQL の ORDER BY で確かめる（SOCAIAGENT-781）。
// created_at だけで並べると、同じ時刻の行の順番が SQL では決まらず、ページをまたいで同じ行が
// 2回出たり、どのページにも出なかったりする。主キーを第2キーに足して並びを固定する。
// 実 DB のページ送りは sqlmock では試せないので、SQL の並び順を見る。
func TestListQueriesHaveUniqueOrder(t *testing.T) {
	schoolID := uint(5)
	countRows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"count"}).AddRow(0) }
	emptyRows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"id"}) }
	order := func(s string) string { return regexp.QuoteMeta("ORDER BY "+s) + ` LIMIT` }

	tests := []struct {
		name string
		// withCount は、一覧の前に件数（SELECT count）を数えるか
		withCount bool
		wantSQL   string
		run       func(db *gorm.DB) error
	}{
		{
			name:      "ユーザー一覧",
			withCount: true,
			wantSQL:   order("created_at desc, id desc"),
			run: func(db *gorm.DB) error {
				_, _, err := repositories.NewUserRepository(db).ListUsersPaged(2, 2, "", nil)
				return err
			},
		},
		{
			name:    "面接履歴（学生）",
			wantSQL: order("created_at DESC, id DESC"),
			run: func(db *gorm.DB) error {
				_, err := repositories.NewInterviewSessionRepository(db).ListByUser(1, 2, 2)
				return err
			},
		},
		{
			name:    "面接一覧（管理者・絞り込みなし）",
			wantSQL: order("interview_sessions.created_at DESC, interview_sessions.id DESC"),
			run: func(db *gorm.DB) error {
				_, err := repositories.NewInterviewSessionRepository(db).ListAll(2, 2, nil, nil, "")
				return err
			},
		},
		{
			// users を JOIN するので、id をテーブル名で修飾しないと「曖昧な列」で SQL がエラーになる
			name: "面接一覧（管理者・担当校あり）",
			wantSQL: regexp.QuoteMeta("JOIN users ON users.id = interview_sessions.user_id") + `.*` +
				order("interview_sessions.created_at DESC, interview_sessions.id DESC"),
			run: func(db *gorm.DB) error {
				_, err := repositories.NewInterviewSessionRepository(db).ListAll(2, 2, &schoolID, nil, "")
				return err
			},
		},
		{
			name:      "応募者一覧（企業ポータル）",
			withCount: true,
			wantSQL:   order("user_application_statuses.created_at DESC, user_application_statuses.id DESC"),
			run: func(db *gorm.DB) error {
				_, _, err := repositories.NewUserApplicationStatusRepository(db).FindByCompanyPaged(1, "", 2, 2)
				return err
			},
		},
		{
			// 同名の企業の並びを固定する。名前で1件だけ取る呼び出し（relation_controller）の選ぶ企業も固定される
			name:      "企業検索（名前あり）",
			withCount: true,
			wantSQL:   order("name ASC, id ASC"),
			run: func(db *gorm.DB) error {
				_, _, err := repositories.NewCompanyQueryRepository(db).GetCompaniesFiltered(2, 2, "", "テスト", "")
				return err
			},
		},
		{
			name:      "企業検索（名前なし。もともと一意）",
			withCount: true,
			wantSQL:   order("updated_at DESC, id ASC"),
			run: func(db *gorm.DB) error {
				_, _, err := repositories.NewCompanyQueryRepository(db).GetCompaniesFiltered(2, 2, "", "", "")
				return err
			},
		},
		{
			// OFFSET は無いが、同率の企業が上位 N 件の境界にあるとき、返る企業が毎回変わらないようにする
			name:    "集合知のランキング",
			wantSQL: order("pass_rate DESC, company_id ASC"),
			run: func(db *gorm.DB) error {
				_, err := repositories.NewCollectiveInsightRepository(db).GetTopPassRateCompanies(10)
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newOrderTestDB(t)
			if tt.withCount {
				mock.ExpectQuery(`SELECT count`).WillReturnRows(countRows())
			}
			mock.ExpectQuery(tt.wantSQL).WillReturnRows(emptyRows())

			if err := tt.run(db); err != nil {
				t.Fatalf("一覧の取得が失敗した（並び順が違う SQL は期待に合わずエラーになる）: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("期待した SQL が発行されなかった: %v", err)
			}
		})
	}
}
