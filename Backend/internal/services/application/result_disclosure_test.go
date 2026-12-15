package application

// 不採用の結果の公開日時のテスト（SOCAIAGENT-911）。
// 実行: cd Backend && go test ./internal/services/application/ -run 'ResultDisclos|HiddenRejection|DisclosedResults' -v

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/notification"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

type recordingNotifier struct{ notices []notification.Notice }

func (r *recordingNotifier) Notify(n notification.Notice) { r.notices = append(r.notices, n) }

func TestResultDisclosure(t *testing.T) {
	now := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	prevUpdated := now.Add(-72 * time.Hour)
	app := &models.UserApplicationStatus{Status: "interview", StatusUpdatedAt: &prevUpdated}
	at := func(d time.Duration) *time.Time { t := now.Add(d); return &t }

	tests := []struct {
		name         string
		discloseAt   *time.Time
		wantErr      bool
		wantDeferred bool
		wantAt       time.Time
	}{
		{"指定なしは即時", nil, false, false, now},
		{"今は即時", at(0), false, false, now},
		{"時計のずれの範囲の過去は即時", at(-5 * time.Minute), false, false, now},
		{"それより前の過去は422", at(-5*time.Minute - time.Second), true, false, time.Time{}},
		{"未来は公開日時まで隠す", at(time.Hour), false, true, now.Add(time.Hour)},
		{"14日ちょうどまでは指定できる", at(14 * 24 * time.Hour), false, true, now.Add(14 * 24 * time.Hour)},
		{"14日を超えると422", at(14*24*time.Hour + time.Second), true, false, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields, deferred, err := resultDisclosure(app, tt.discloseAt, now)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidResultDiscloseAt) {
					t.Fatalf("err = %v, want ErrInvalidResultDiscloseAt", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if deferred != tt.wantDeferred {
				t.Fatalf("deferred = %v", deferred)
			}
			if got, _ := fields["result_disclose_at"].(time.Time); !got.Equal(tt.wantAt) {
				t.Errorf("result_disclose_at = %v, want %v", fields["result_disclose_at"], tt.wantAt)
			}
			_, hasBefore := fields["status_before_result"]
			if hasBefore != tt.wantDeferred {
				t.Fatalf("前の状態を残すか = %v", hasBefore)
			}
			if tt.wantDeferred {
				// 旧表記は現行コードへ寄せて残す（学生にそのまま見せるため）
				if fields["status_before_result"] != "interview_in_progress" || fields["status_updated_at_before_result"] != &prevUpdated {
					t.Errorf("前の状態 = %v / %v", fields["status_before_result"], fields["status_updated_at_before_result"])
				}
			}
		})
	}
}

// expectFindApplication は FindByID（応募と企業の Preload）を期待させる。
func expectFindApplication(mock sqlmock.Sqlmock, cols []string, vals ...any) {
	rows := sqlmock.NewRows(cols)
	args := make([]driver.Value, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	rows.AddRow(args...)
	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses`").WillReturnRows(rows)
	mock.ExpectQuery("SELECT \\* FROM `companies`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(10, "テスト企業"))
}

// TestUpdateStatusForCompanyPortal_ResultDisclosure は、企業が不採用にしたときに公開日時で
// 学生への通知を出し分けることを検証する。企業側の status は常に rejected になる。
func TestUpdateStatusForCompanyPortal_ResultDisclosure(t *testing.T) {
	future := time.Now().Add(48 * time.Hour)
	notes := "面接の所感"
	same := ""
	skewed := time.Now().Add(-time.Minute)
	tests := []struct {
		name       string
		discloseAt *time.Time
		notes      *string
		wantNotify bool
		wantErr    error
		wantBefore any // UPDATE の status_before_result（nil なら列ごと無い）
	}{
		{"公開日時が未来なら通知しない", &future, nil, false, nil, "interview_scheduled"},
		{"公開日時を省略すると即時に通知する", nil, nil, true, nil, nil},
		{"公開日時が未来でメモを変えるなら422", &future, &notes, false, ErrInvalidResultDiscloseAt, nil},
		{"公開日時が未来でもメモが同じなら受け付ける", &future, &same, false, nil, "interview_scheduled"},
		{"時計のずれの範囲の過去はその場で1回だけ通知する", &skewed, nil, true, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newSQLMockDB(t)
			n := &recordingNotifier{}
			s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db), notifier: n}
			// 企業スコープの確認と updateStatus で2回読む
			for range 2 {
				expectFindApplication(mock, []string{"id", "user_id", "company_id", "status", "notes"}, 5, 1, 10, "interview_scheduled", "")
			}
			if tt.wantErr == nil {
				mock.ExpectBegin()
				if tt.wantBefore != nil {
					// 列はキーの昇順: result_disclose_at, status, status_before_result, status_updated_at, status_updated_at_before_result, updated_at
					args := []driver.Value{sqlmock.AnyArg(), "rejected", tt.wantBefore, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), uint(5), "interview_scheduled"}
					if tt.notes != nil {
						args = append([]driver.Value{*tt.notes}, args...) // notes は先頭の列
					}
					mock.ExpectExec("UPDATE `user_application_statuses` SET .*`status_before_result`=\\?.* WHERE id = \\? AND status = \\?").
						WithArgs(args...).
						WillReturnResult(sqlmock.NewResult(0, 1))
				} else {
					mock.ExpectExec("UPDATE `user_application_statuses` SET `result_disclose_at`=\\?,`status`=\\?,`status_updated_at`=\\?,`updated_at`=\\? WHERE id = \\? AND status = \\?").
						WithArgs(sqlmock.AnyArg(), "rejected", sqlmock.AnyArg(), sqlmock.AnyArg(), uint(5), "interview_scheduled").
						WillReturnResult(sqlmock.NewResult(0, 1))
				}
				mock.ExpectCommit()
			}

			app, err := s.UpdateStatusForCompanyPortal(5, 10, "rejected", tt.notes, tt.discloseAt)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if app.Status != "rejected" || app.ResultDiscloseAt == nil {
					t.Errorf("企業側の status = %q / 公開日時 = %v", app.Status, app.ResultDiscloseAt)
				}
				if tt.wantBefore != nil && !app.ResultDiscloseAt.Equal(*tt.discloseAt) {
					t.Errorf("公開日時 = %v, want %v", app.ResultDiscloseAt, tt.discloseAt)
				}
			}
			if (len(n.notices) == 1) != tt.wantNotify || len(n.notices) > 1 {
				t.Errorf("通知 = %v, want notify=%v", n.notices, tt.wantNotify)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql: %v", err)
			}
		})
	}
}

// TestHiddenRejection_StudentActions は、公開日時前の不採用に学生が操作しても、
// 応答やエラーの文言から不採用が漏れないことを検証する。
func TestHiddenRejection_StudentActions(t *testing.T) {
	future := time.Now().Add(time.Hour)
	cols := []string{"id", "user_id", "company_id", "status", "result_disclose_at", "status_before_result"}

	t.Run("辞退は受け付けて不採用を辞退で置き換える", func(t *testing.T) {
		db, mock := newSQLMockDB(t)
		n := &recordingNotifier{}
		s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db), notifier: n}
		expectFindApplication(mock, cols, 5, 1, 10, "rejected", future, "interview_scheduled")
		mock.ExpectBegin()
		// 公開・通知済みになっていたら置き換えない（status_before_result と公開日時を条件にする）
		mock.ExpectExec("UPDATE `user_application_statuses` SET `status`=\\?,`status_before_result`=\\?,`status_updated_at`=\\?,`status_updated_at_before_result`=\\?,`updated_at`=\\? WHERE id = \\? AND status = \\? AND status_before_result IS NOT NULL AND result_disclose_at > \\?").
			WithArgs("withdrawn", nil, sqlmock.AnyArg(), nil, sqlmock.AnyArg(), uint(5), "rejected", sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		app, err := s.Withdraw(5, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		if app.Status != "withdrawn" || len(n.notices) != 0 {
			t.Errorf("status=%q notices=%v", app.Status, n.notices)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("sql: %v", err)
		}
	})

	for _, tc := range []struct {
		name string
		call func(*ApplicationService) error
	}{
		{"承諾のエラーに不採用を出さない", func(s *ApplicationService) error { _, err := s.Accept(5, 1, false); return err }},
		{"許されない遷移のエラーに不採用を出さない", func(s *ApplicationService) error {
			_, err := s.UpdateStatus(5, 1, "accepted", nil, false)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newSQLMockDB(t)
			s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db)}
			expectFindApplication(mock, cols, 5, 1, 10, "rejected", future, "interview_scheduled")
			err := tc.call(s)
			if err == nil || strings.Contains(err.Error(), "rejected") || !strings.Contains(err.Error(), "interview_scheduled") {
				t.Fatalf("err = %v（不合格前の状態で答えること）", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql: %v", err)
			}
		})
	}

	t.Run("管理者は公開日時前でも不採用として扱う", func(t *testing.T) {
		db, mock := newSQLMockDB(t)
		s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db)}
		expectFindApplication(mock, cols, 5, 1, 10, "rejected", future, "interview_scheduled")
		_, err := s.UpdateStatus(5, 0, "withdrawn", nil, true)
		if err == nil || !strings.HasPrefix(err.Error(), "application_already_closed:") {
			t.Fatalf("err = %v", err)
		}
	})
}

// TestNotifyDisclosedResults は、公開日時を過ぎた不採用を取れた分だけ1回ずつ通知することを検証する。
func TestNotifyDisclosedResults(t *testing.T) {
	db, mock := newSQLMockDB(t)
	n := &recordingNotifier{}
	s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db), notifier: n}
	now := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)

	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE status = \\? AND result_disclose_at <= \\? AND status_before_result IS NOT NULL ORDER BY id LIMIT \\?").
		WithArgs("rejected", now, 200).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}).
			AddRow(5, 1, 10, "rejected").AddRow(6, 2, 10, "rejected"))
	mock.ExpectQuery("SELECT \\* FROM `companies`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(10, "テスト企業"))
	for _, c := range []struct {
		id       uint
		affected int64
	}{{5, 1}, {6, 0}} { // 6 は別のタスクが先に取った
		mock.ExpectBegin()
		mock.ExpectExec("UPDATE `user_application_statuses` SET `status_before_result`=\\?,`status_updated_at_before_result`=\\?,`updated_at`=\\? WHERE id = \\? AND status = \\? AND status_before_result IS NOT NULL").
			WithArgs(nil, nil, sqlmock.AnyArg(), c.id, "rejected").
			WillReturnResult(sqlmock.NewResult(0, c.affected))
		mock.ExpectCommit()
	}

	s.NotifyDisclosedResults(now)
	if len(n.notices) != 1 || n.notices[0].UserID != 1 || n.notices[0].Title != "選考結果のお知らせ" {
		t.Fatalf("notices = %+v", n.notices)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

// 通知先が無いときは取り出さない（通知済みとして消費しない）。
func TestNotifyDisclosedResults_NoNotifierDoesNotClaim(t *testing.T) {
	db, mock := newSQLMockDB(t)
	s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db)}
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	s.NotifyDisclosedResults(time.Now())
	if err := mock.ExpectationsWereMet(); err == nil {
		t.Fatal("通知先が無いのに取り出した")
	}
}

// 取り出しが途中で失敗しても、取れた分は通知する（取った時点で前の状態を消すので、出さないと二度と出ない）。
func TestNotifyDisclosedResults_PartialClaimFailure(t *testing.T) {
	db, mock := newSQLMockDB(t)
	n := &recordingNotifier{}
	s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db), notifier: n}
	now := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)

	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses` WHERE status = \\?").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}).
			AddRow(5, 1, 10, "rejected").AddRow(6, 2, 10, "rejected"))
	mock.ExpectQuery("SELECT \\* FROM `companies`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(10, "テスト企業"))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_application_statuses`").WithArgs(nil, nil, sqlmock.AnyArg(), uint(5), "rejected").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_application_statuses`").WithArgs(nil, nil, sqlmock.AnyArg(), uint(6), "rejected").
		WillReturnError(errors.New("db down"))
	mock.ExpectRollback()

	s.NotifyDisclosedResults(now)
	if len(n.notices) != 1 || n.notices[0].UserID != 1 {
		t.Fatalf("notices = %+v", n.notices)
	}
}

type fakeInterviewLister struct{ ivs []models.SelectionInterview }

func (f *fakeInterviewLister) ListInterviews(context.Context, []uint) ([]models.SelectionInterview, error) {
	return f.ivs, nil
}

// 公開日時までの間に面接の予定があれば 422（学生が参加して誰も来ないことで結果が分かるため）。
func TestUpdateStatusForCompanyPortal_InterviewBeforeDisclosure(t *testing.T) {
	disclose := time.Now().Add(72 * time.Hour)
	tests := []struct {
		name    string
		at      time.Time
		wantErr bool
	}{
		{"公開日時より前の面接があれば422", time.Now().Add(24 * time.Hour), true},
		{"公開日時より後の面接なら受け付ける", disclose.Add(time.Hour), false},
		{"終わった面接なら受け付ける", time.Now().Add(-24 * time.Hour), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newSQLMockDB(t)
			s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db), notifier: &recordingNotifier{}}
			s.SetInterviewLister(&fakeInterviewLister{ivs: []models.SelectionInterview{{ApplicationID: 5, ScheduledAt: tt.at}}})
			for range 2 {
				expectFindApplication(mock, []string{"id", "user_id", "company_id", "status"}, 5, 1, 10, "interview_scheduled")
			}
			if !tt.wantErr {
				mock.ExpectBegin()
				mock.ExpectExec("UPDATE `user_application_statuses`").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			_, err := s.UpdateStatusForCompanyPortal(5, 10, "rejected", nil, &disclose)
			if tt.wantErr != errors.Is(err, ErrInvalidResultDiscloseAt) || (!tt.wantErr && err != nil) {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql: %v", err)
			}
		})
	}
}
