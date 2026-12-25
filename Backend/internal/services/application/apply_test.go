package application

// Apply の重複判定・match所有権検証のテスト（#1017）
//
// 実行: cd Backend && go test ./internal/services/application/... -run Apply -v

import (
	"Backend/internal/models"
	"context"
	"errors"
	"testing"

	"Backend/internal/repositories"
	"Backend/internal/services/shared"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// stubApplyMatchRepo は Apply のテスト用最小モック（ToggleFavorite用スタブと同じパターン）。
type stubApplyMatchRepo struct {
	findByIDResult *models.UserCompanyMatch
	findByIDErr    error
}

func (s *stubApplyMatchRepo) CreateOrUpdate(*models.UserCompanyMatch) error { return nil }
func (s *stubApplyMatchRepo) CreateOrUpdateBatch(uint, string, []*models.UserCompanyMatch) (int, error) {
	return 0, nil
}
func (s *stubApplyMatchRepo) FindTopMatchesByUserAndSession(uint, string, int) ([]*models.UserCompanyMatch, error) {
	return nil, nil
}
func (s *stubApplyMatchRepo) FindFavoritedByUser(context.Context, uint) ([]*models.UserCompanyMatch, error) {
	return nil, nil
}
func (s *stubApplyMatchRepo) FindByID(uint) (*models.UserCompanyMatch, error) {
	return s.findByIDResult, s.findByIDErr
}
func (s *stubApplyMatchRepo) MarkAsViewed(uint) error                             { return nil }
func (s *stubApplyMatchRepo) ToggleFavorite(uint) error                           { return nil }
func (s *stubApplyMatchRepo) SetFavorite(context.Context, uint, bool) error       { return nil }
func (s *stubApplyMatchRepo) UnfavoriteCompany(context.Context, uint, uint) error { return nil }
func (s *stubApplyMatchRepo) MarkAsApplied(uint) error                            { return nil }
func (s *stubApplyMatchRepo) GetMatchStatistics(uint, string) (map[string]any, error) {
	return nil, nil
}

// newSQLMockDB はトランザクションを含むApplyのテスト用にmysql+sqlmockのgorm.DBを生成する。
func newSQLMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}
	return db, mock
}

func TestApply_NotFoundOnMissingMatch(t *testing.T) {
	repo := &stubApplyMatchRepo{findByIDErr: gorm.ErrRecordNotFound}
	s := &ApplicationService{matchRepo: repo}

	_, err := s.Apply(1, 10, 999)
	if !errors.Is(err, shared.ErrNotFound) {
		t.Fatalf("got %v want shared.ErrNotFound", err)
	}
}

func TestApply_ForbiddenOnOtherUsersMatch(t *testing.T) {
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 2, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo}

	// userID=1 だが match の所有者は userID=2
	_, err := s.Apply(1, 10, 5)
	if !errors.Is(err, shared.ErrForbidden) {
		t.Fatalf("got %v want shared.ErrForbidden", err)
	}
}

func TestApply_BadRequestOnCompanyMismatch(t *testing.T) {
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo}

	// body の company_id(999) が match.CompanyID(10) と不一致
	_, err := s.Apply(1, 999, 5)
	if err == nil {
		t.Fatal("company_id 不一致はエラーになるべき")
	}
	if errors.Is(err, shared.ErrNotFound) || errors.Is(err, shared.ErrForbidden) || errors.Is(err, shared.ErrDuplicateActiveApplication) {
		t.Fatalf("company_id 不一致は他のエラー種別と区別されるべき: %v", err)
	}
}

func TestApply_DuplicateActiveApplication(t *testing.T) {
	db, mock := newSQLMockDB(t)
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo, appRepo: repositories.NewUserApplicationStatusRepository(db)}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE user_id = \\? AND company_id = \\? AND \\(status NOT IN \\(\\?,\\?,\\?\\)").
		WithArgs(uint(1), uint(10), "accepted", "withdrawn", "rejected", "rejected", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}).
			AddRow(1, 1, 10, "document_screening"))
	mock.ExpectRollback()

	_, err := s.Apply(1, 10, 5)
	if !errors.Is(err, shared.ErrDuplicateActiveApplication) {
		t.Fatalf("got %v want shared.ErrDuplicateActiveApplication", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

// TestApply_HiddenRejectionCountsAsActive は、公開日時前の不採用を進行中として数え、
// 新しい応募を作らないことを検証する（SOCAIAGENT-911）。学生には進行中に見えているため。
func TestApply_HiddenRejectionCountsAsActive(t *testing.T) {
	db, mock := newSQLMockDB(t)
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo, appRepo: repositories.NewUserApplicationStatusRepository(db)}

	mock.ExpectBegin()
	mock.ExpectQuery("WHERE user_id = \\? AND company_id = \\? AND \\(status NOT IN \\(\\?,\\?,\\?\\) OR \\(status = \\? AND result_disclose_at > \\?\\)\\)").
		WithArgs(uint(1), uint(10), "accepted", "withdrawn", "rejected", "rejected", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}).
			AddRow(1, 1, 10, "rejected"))
	mock.ExpectRollback()

	_, err := s.Apply(1, 10, 5)
	if !errors.Is(err, shared.ErrDuplicateActiveApplication) {
		t.Fatalf("got %v want shared.ErrDuplicateActiveApplication", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

func TestApply_SucceedsAndMarksApplied(t *testing.T) {
	db, mock := newSQLMockDB(t)
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo, appRepo: repositories.NewUserApplicationStatusRepository(db)}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE user_id = \\? AND company_id = \\? AND \\(status NOT IN \\(\\?,\\?,\\?\\)").
		WithArgs(uint(1), uint(10), "accepted", "withdrawn", "rejected", "rejected", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectExec("INSERT INTO `user_application_statuses`").
		WillReturnResult(sqlmock.NewResult(100, 1))
	mock.ExpectExec("UPDATE `user_company_matches` SET `is_applied`=\\?").
		WithArgs(true, sqlmock.AnyArg(), uint(5)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	app, err := s.Apply(1, 10, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if app.Status != "applied" {
		t.Fatalf("got status %q want applied", app.Status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

type failEvents struct{ called int }

func (f *failEvents) RecordStatusEvent(context.Context, *models.ApplicationStatusEvent) error {
	f.called++
	return errors.New("history down")
}

func TestApply_StatusEventFailureDoesNotFailApply(t *testing.T) {
	db, mock := newSQLMockDB(t)
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10, MatchScore: 70}}
	events := &failEvents{}
	s := &ApplicationService{matchRepo: repo, appRepo: repositories.NewUserApplicationStatusRepository(db), events: events}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE user_id = \\? AND company_id = \\? AND \\(status NOT IN \\(\\?,\\?,\\?\\)").
		WithArgs(uint(1), uint(10), "accepted", "withdrawn", "rejected", "rejected", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectExec("INSERT INTO `user_application_statuses`").
		WillReturnResult(sqlmock.NewResult(100, 1))
	mock.ExpectExec("UPDATE `user_company_matches` SET `is_applied`=\\?").
		WithArgs(true, sqlmock.AnyArg(), uint(5)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if _, err := s.Apply(1, 10, 5); err != nil {
		t.Fatalf("履歴の失敗で応募が落ちた: %v", err)
	}
	if events.called != 1 {
		t.Fatalf("called = %d", events.called)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

// MarkAsApplied相当のUPDATEが失敗した場合、応募のCreateごとロールバックされ、
// 中途半端な状態（応募だけ作られてis_appliedが更新されない）が残らないことを確認する。
func TestApply_RollsBackWhenMarkAppliedFails(t *testing.T) {
	db, mock := newSQLMockDB(t)
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo, appRepo: repositories.NewUserApplicationStatusRepository(db)}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE user_id = \\? AND company_id = \\? AND \\(status NOT IN \\(\\?,\\?,\\?\\)").
		WithArgs(uint(1), uint(10), "accepted", "withdrawn", "rejected", "rejected", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectExec("INSERT INTO `user_application_statuses`").
		WillReturnResult(sqlmock.NewResult(100, 1))
	mock.ExpectExec("UPDATE `user_company_matches` SET `is_applied`=\\?").
		WithArgs(true, sqlmock.AnyArg(), uint(5)).
		WillReturnError(errors.New("db down"))
	mock.ExpectRollback()

	_, err := s.Apply(1, 10, 5)
	if err == nil {
		t.Fatal("MarkAsApplied相当の更新が失敗した場合はエラーになるべき")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("ロールバックされていない可能性がある: %v", err)
	}
}

// terminalStatusList は Apply の重複チェッククエリに使う終了状態一覧。
// terminalStatuses マップ（UpdateStatus が参照）と内容が一致していることを保証する
// （テーブル駆動: 全ステータス × 終了状態判定の一致確認）。
func TestTerminalStatusListMatchesTerminalStatusesMap(t *testing.T) {
	if len(terminalStatusList) != len(terminalStatuses) {
		t.Fatalf("terminalStatusList(%v) と terminalStatuses(%v) の件数が不一致", terminalStatusList, terminalStatuses)
	}
	for _, status := range terminalStatusList {
		if !terminalStatuses[status] {
			t.Errorf("terminalStatusList の %s が terminalStatuses に無い", status)
		}
	}

	for _, status := range ValidStatuses {
		wantTerminal := terminalStatuses[status]
		gotInList := false
		for _, s := range terminalStatusList {
			if s == status {
				gotInList = true
				break
			}
		}
		if wantTerminal != gotInList {
			t.Errorf("%s: terminalStatuses=%v だが terminalStatusList 含有=%v", status, wantTerminal, gotInList)
		}
	}
}

// 並行リクエストで、先に確認した時点では進行中の応募が無かったのに、INSERT の時点で
// DB の一意制約(active_dedup_key)に弾かれた場合も、重複として返す(500 にしない)。
// これが最終防御なので、確認のクエリが空振りした後の経路を固定する。
func TestApply_UniqueConstraintRaceIsDuplicate(t *testing.T) {
	db, mock := newSQLMockDB(t)
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo, appRepo: repositories.NewUserApplicationStatusRepository(db)}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE user_id = \\? AND company_id = \\? AND \\(status NOT IN").
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectExec("INSERT INTO `user_application_statuses`").
		WillReturnError(&mysqldriver.MySQLError{Number: 1062, Message: "Duplicate entry for key 'active_dedup_key'"})
	mock.ExpectRollback()

	_, err := s.Apply(1, 10, 5)
	if !errors.Is(err, shared.ErrDuplicateActiveApplication) {
		t.Fatalf("got %v want shared.ErrDuplicateActiveApplication", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

// 一意制約以外の INSERT の失敗は、重複にせず、そのまま返す。
func TestApply_InsertFailureIsNotDuplicate(t *testing.T) {
	db, mock := newSQLMockDB(t)
	repo := &stubApplyMatchRepo{findByIDResult: &models.UserCompanyMatch{ID: 5, UserID: 1, CompanyID: 10}}
	s := &ApplicationService{matchRepo: repo, appRepo: repositories.NewUserApplicationStatusRepository(db)}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses`").WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectExec("INSERT INTO `user_application_statuses`").
		WillReturnError(&mysqldriver.MySQLError{Number: 1213, Message: "Deadlock found"})
	mock.ExpectRollback()

	_, err := s.Apply(1, 10, 5)
	if err == nil || errors.Is(err, shared.ErrDuplicateActiveApplication) {
		t.Fatalf("got %v, 重複以外のエラーとして返すこと", err)
	}
}

func (s *stubApplyMatchRepo) FindTopMatchesByScore(_ context.Context, userID uint, sessionID string, limit int) ([]*models.UserCompanyMatch, error) {
	return s.FindTopMatchesByUserAndSession(userID, sessionID, limit)
}
