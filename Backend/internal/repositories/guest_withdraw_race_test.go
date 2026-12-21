package repositories

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/terms"
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

// SOCAIAGENT-721: 古いゲスト掃除の最終更新は is_guest=1・非管理者・未退会の条件付き。
// 本登録や管理者付与が先だと RowsAffected=0 で ErrNotStaleGuest になり、退会記録も巻き戻る。
func TestWithdrawStaleGuest_本登録と重なったら巻き戻す(t *testing.T) {
	cutoff := time.Date(2026, 11, 15, 3, 0, 0, 0, time.UTC)
	now := cutoff.Add(7 * 24 * time.Hour)
	old := cutoff.Add(-time.Hour)
	db, mock := newWithdrawalTestDB(t)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "email", "is_guest", "is_admin", "created_at", "withdrawn_at"}).
			AddRow(9, "guest@example.com", true, false, old, nil))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT count(*) FROM `user_refresh_tokens` WHERE user_id = ? AND created_at >= ?")).
		WithArgs(9, cutoff).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("interview_videos|resume_documents").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("resume_documents|interview_videos").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec("INSERT INTO `withdrawn_users`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("DELETE FROM `pending_registrations`").
		WillReturnResult(sqlmock.NewResult(0, 0))
	// 読取り後に管理者へ変わると is_admin=false の条件に合わず 0 件になる。
	mock.ExpectExec("UPDATE `users` SET .* WHERE \\(id = \\? AND withdrawn_at IS NULL\\) AND \\(is_guest = \\? AND is_admin = \\?\\)").
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			uint(9), true, false,
		).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	err := NewUserWithdrawalRepository(db).WithdrawStaleGuest(
		context.Background(), 9, cutoff, now,
		func(u *models.User, _ []string) models.WithdrawnUser {
			return models.WithdrawnUser{UserID: u.ID, PurgeAfter: now.Add(24 * time.Hour)}
		},
	)
	if !errors.Is(err, repository.ErrNotStaleGuest) {
		t.Fatalf("err = %v, want ErrNotStaleGuest", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL が想定と違う: %v", err)
	}
}

func TestPromoteGuestUser_未退会のゲストだけ更新する(t *testing.T) {
	db, mock := newWithdrawalTestDB(t)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `users` SET .* WHERE id = \\? AND is_guest = \\? AND is_admin = \\? AND withdrawn_at IS NULL").
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), "a@example.com", sqlmock.AnyArg(), sqlmock.AnyArg(),
			false, "太郎", "hash", sqlmock.AnyArg(), sqlmock.AnyArg(), "新卒", sqlmock.AnyArg(),
			uint(9), true, false,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	ok, err := NewUserRepository(db).PromoteGuestUser(context.Background(), &models.User{
		ID: 9, Email: "a@example.com", Password: "hash", Name: "太郎", TargetLevel: "新卒",
	})
	if err != nil {
		t.Fatalf("PromoteGuestUser: %v", err)
	}
	if !ok {
		t.Fatal("更新できたのに false")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL が想定と違う: %v", err)
	}
}

func TestPromoteGuestUser_退会済みなら更新しない(t *testing.T) {
	db, mock := newWithdrawalTestDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE `users` SET")).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	ok, err := NewUserRepository(db).PromoteGuestUser(context.Background(), &models.User{
		ID: 9, Email: "a@example.com", Password: "hash", Name: "太郎",
	})
	if err != nil {
		t.Fatalf("PromoteGuestUser: %v", err)
	}
	if ok {
		t.Fatal("0件なのに true")
	}
}

func TestPromoteGuestUser_同意の保存失敗時は昇格も巻き戻す(t *testing.T) {
	for _, writeFails := range []bool{false, true} {
		db, mock := newWithdrawalTestDB(t)
		user := &models.User{ID: 9, Email: "a@example.com", Password: "hash", Name: "太郎", RegistrationConsent: terms.Versions{Terms: "2026-12-21", Privacy: terms.PrivacyVersion}}
		mock.ExpectBegin()
		mock.ExpectExec(regexp.QuoteMeta("UPDATE `users` SET")).WillReturnResult(sqlmock.NewResult(0, 1))
		insert := mock.ExpectExec("INSERT INTO `terms_consents`").WithArgs(
			models.TermsSubjectUser, uint(9), "terms", user.RegistrationConsent.Terms, sqlmock.AnyArg(),
			models.TermsSubjectUser, uint(9), "privacy", user.RegistrationConsent.Privacy, sqlmock.AnyArg(),
		)
		if writeFails {
			insert.WillReturnError(errors.New("consent write failed"))
			mock.ExpectRollback()
		} else {
			insert.WillReturnResult(sqlmock.NewResult(1, 2))
			mock.ExpectCommit()
		}
		ok, err := NewUserRepository(db).PromoteGuestUser(context.Background(), user)
		if ok == writeFails || (err != nil) != writeFails {
			t.Fatalf("writeFails=%t: ok=%t err=%v", writeFails, ok, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	}
}
