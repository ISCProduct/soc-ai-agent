package repositories_test

import (
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/repositories"
)

// newAppStatusRepo は発行SQLを記録する sqlmock 付きのリポジトリを返す。
func newAppStatusRepo(t *testing.T) (*repositories.UserApplicationStatusRepository, sqlmock.Sqlmock, *[]string) {
	t.Helper()
	captured := &[]string{}
	matcher := sqlmock.QueryMatcherFunc(func(expectedSQL, actualSQL string) error {
		*captured = append(*captured, actualSQL)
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
	return repositories.NewUserApplicationStatusRepository(db), mock, captured
}

// TestFindAll_ScopedBySchool は担当校の絞り込みがクエリ条件に入ることを検証する（#1157）。
//
// コントローラのテストは *uint がサービス層へ渡ることしか見ないため、
// JOIN や列修飾の誤りはここでしか検出できない。
func TestFindAll_ScopedBySchool(t *testing.T) {
	repo, mock, captured := newAppStatusRepo(t)
	schoolID := uint(5)

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_application_statuses` JOIN users").
		WithArgs(schoolID, schoolID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	// 学園一致の条件も入る（#1675）。素の school_id だけだと他学園の学生の応募が混ざる。
	mock.ExpectQuery("SELECT .* FROM `user_application_statuses` JOIN users ON users.id = user_application_statuses.user_id WHERE users.school_id = \\? AND users.organization_id = \\(SELECT organization_id FROM schools WHERE id = \\?\\)").
		WithArgs(schoolID, schoolID, 50).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}))

	if _, _, err := repo.FindAll(0, 0, "", &schoolID, "", 50, 0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	sql := (*captured)[1]
	// created_at は users 側にも存在するため、修飾を外すと MySQL が
	// "Column 'created_at' in order clause is ambiguous" で落ちる
	// 同時刻の行がページ境界で重複・欠落しないよう id を第2キーにする（SOCAIAGENT-739）
	if !strings.Contains(sql, "ORDER BY user_application_statuses.created_at DESC, user_application_statuses.id DESC") {
		t.Errorf("ORDER BY が修飾されていない: %s", sql)
	}
}

// TestFindAll_NoSchoolFilterKeepsQueryUnchanged は絞り込みなし(プラットフォーム管理者・
// 企業オーナー経路)では JOIN が付かないことを検証する。
func TestFindAll_NoSchoolFilterKeepsQueryUnchanged(t *testing.T) {
	repo, mock, captured := newAppStatusRepo(t)

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_application_statuses` WHERE user_id = \\?").
		WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE user_id = \\?").
		WithArgs(uint(7), 50).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}))

	if _, _, err := repo.FindAll(7, 0, "", nil, "", 50, 0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	for _, q := range *captured {
		if strings.Contains(q, "JOIN users") {
			t.Errorf("絞り込みなしなのに JOIN が付いている: %s", q)
		}
	}
}

// TestFindAll_LimitOffsetAndTotal は一覧に LIMIT/OFFSET が付き、総件数を別に数えることを検証する（SOCAIAGENT-739）。
func TestFindAll_LimitOffsetAndTotal(t *testing.T) {
	repo, mock, captured := newAppStatusRepo(t)

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_application_statuses` WHERE company_id = \\?").
		WithArgs(uint(3)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(123))
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE company_id = \\? ORDER BY user_application_statuses.created_at DESC, user_application_statuses.id DESC LIMIT \\? OFFSET \\?").
		WithArgs(uint(3), 20, 40).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}).AddRow(1, 1, 3, "applied"))
	mock.ExpectQuery("SELECT \\* FROM `companies`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(3))
	mock.ExpectQuery("SELECT `id`,`name`,`email` FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "テスト太郎"))

	got, total, err := repo.FindAll(0, 3, "", nil, "", 20, 40)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 123 || len(got) != 1 {
		t.Errorf("total=%d len=%d, want 123/1", total, len(got))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("%v (SQL: %v)", err, *captured)
	}
}

// TestFindOwnerSchoolID は応募の所有ユーザーの学校IDを users から引くことを検証する（#1157）。
func TestFindOwnerSchoolID(t *testing.T) {
	repo, mock, _ := newAppStatusRepo(t)

	// 学校は本人の学園に属するものだけ所属校として認める（#1675）。
	mock.ExpectQuery("SELECT s.id AS school_id FROM `user_application_statuses` JOIN users ON users.id = user_application_statuses.user_id LEFT JOIN schools s ON s.id = users.school_id AND s.organization_id = users.organization_id WHERE user_application_statuses.id = \\?").
		WithArgs(uint(42), 1).
		WillReturnRows(sqlmock.NewRows([]string{"school_id"}).AddRow(9))

	got, err := repo.FindOwnerSchoolID(42)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || *got != 9 {
		t.Fatalf("school_id = %v, want 9", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestFindOwnerSchoolID_NullSchool は学校未所属の生徒では nil が返ることを検証する。
// nil は CanAdminAccessSchool 側で「制限adminには見せない」と解釈される（fail-closed）。
func TestFindOwnerSchoolID_NullSchool(t *testing.T) {
	repo, mock, _ := newAppStatusRepo(t)

	// 学園が一致しない場合もここに合流する（s.id が NULL になる / #1675）。
	mock.ExpectQuery("SELECT s.id AS school_id FROM `user_application_statuses`.*LEFT JOIN schools s ON s.id = users.school_id AND s.organization_id = users.organization_id").
		WithArgs(uint(43), 1).
		WillReturnRows(sqlmock.NewRows([]string{"school_id"}).AddRow(nil))

	got, err := repo.FindOwnerSchoolID(43)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Fatalf("school_id = %v, want nil", *got)
	}
}

// TestFindAll_StudentNameSearch は氏名検索が users の JOIN と name の LIKE になり、
// LIKE のワイルドカードを文字どおり扱い、担当校の絞り込みと JOIN を1回に共有することを検証する（SOCAIAGENT-1014）。
func TestFindAll_StudentNameSearch(t *testing.T) {
	schoolID := uint(5)
	tests := []struct {
		name      string
		school    *uint
		input     string
		wantLike  string
		wantJoins int
	}{
		{name: "氏名のみ", input: "テスト", wantLike: "%テスト%", wantJoins: 1},
		{name: "ワイルドカードは文字として扱う", input: "100%_!", wantLike: "%100!%!_!!%", wantJoins: 1},
		{name: "担当校と併用しても JOIN は1回", school: &schoolID, input: "テスト", wantLike: "%テスト%", wantJoins: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock, captured := newAppStatusRepo(t)
			mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_application_statuses` JOIN users").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectQuery("SELECT .* FROM `user_application_statuses` JOIN users").
				WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}))

			if _, _, err := repo.FindAll(0, 0, "", tt.school, tt.input, 50, 0); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			for _, sql := range *captured {
				if !strings.Contains(sql, "users.name LIKE ? ESCAPE '!'") {
					t.Errorf("氏名の LIKE 条件が無い: %s", sql)
				}
				if got := strings.Count(sql, "JOIN users"); got != tt.wantJoins {
					t.Errorf("JOIN users = %d回, want %d: %s", got, tt.wantJoins, sql)
				}
			}
		})
	}
}

// TestFindAll_EmptyStudentNameNoJoin は氏名が空なら JOIN も LIKE も付かないことを検証する。
func TestFindAll_EmptyStudentNameNoJoin(t *testing.T) {
	repo, mock, captured := newAppStatusRepo(t)
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_application_statuses`").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}))
	if _, _, err := repo.FindAll(0, 0, "", nil, "", 50, 0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, sql := range *captured {
		if strings.Contains(sql, "JOIN users") || strings.Contains(sql, "users.name") {
			t.Errorf("氏名なしなのに users を使っている: %s", sql)
		}
	}
}
