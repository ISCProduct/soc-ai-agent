package repositories

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// #2262 のレビュー: users を保存する経路（用途ごとの更新・退会の Withdraw）は、
// 学習利用の同意（allow_training_use）を書かない。読み込んだ時点の古い値で書き戻すと、
// その間に本人が取り消した同意が元に戻り、履歴（training_consent_events）とも食い違う。
//
// 発行される SQL をすべて記録し、users の UPDATE に allow_training_use が無いことを確かめる。

// sqlRecorder は、どの SQL にも当てはまる期待を置き、実行された SQL を記録する。
// 狙った文（users の UPDATE）の中身だけを見たいので、ほかの文の並びには依存しない。
type sqlRecorder struct {
	mu   sync.Mutex
	sqls []string
}

func (r *sqlRecorder) match(_, actual string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sqls = append(r.sqls, actual)
	return nil
}

func (r *sqlRecorder) find(prefix string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var got []string
	for _, s := range r.sqls {
		if strings.HasPrefix(s, prefix) {
			got = append(got, s)
		}
	}
	return got
}

func newRecordingDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, *sqlRecorder) {
	t.Helper()
	rec := &sqlRecorder{}
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(rec.match)))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}
	return db, mock, rec
}

// assertUserUpdateOmitsTrainingConsent は、users の UPDATE が1本以上あり、どれも allow_training_use を書かないことを確かめる。
func assertUserUpdateOmitsTrainingConsent(t *testing.T, rec *sqlRecorder) {
	t.Helper()
	updates := rec.find("UPDATE `users` SET")
	if len(updates) == 0 {
		t.Fatalf("users の UPDATE が実行されていない: %v", rec.sqls)
	}
	for _, s := range updates {
		if strings.Contains(s, "`allow_training_use`") {
			t.Errorf("users の更新が allow_training_use を書いている: %s", s)
		}
	}
}

// updatedColumns は「UPDATE `users` SET `a`=?,`b`=? WHERE ...」の SET に並ぶ列名を返す。
func updatedColumns(sql string) []string {
	set, _, _ := strings.Cut(strings.TrimPrefix(sql, "UPDATE `users` SET "), " WHERE ")
	var cols []string
	for _, part := range strings.Split(set, ",") {
		name, _, _ := strings.Cut(part, "=")
		cols = append(cols, strings.Trim(name, "` "))
	}
	slices.Sort(cols)
	return cols
}

// SOCAIAGENT-968: users の更新は用途ごとに決めた列だけを書く。行を丸ごと保存すると、読んでから書くまでの間に
// 別の処理（パスワード再設定・退会・同意の取り消しなど）が書いた列を、読んだ時点の値で戻してしまう。
// どのメソッドも、決めた列（と updated_at）以外を書かず、学習利用の同意（#2168）も書かない。
func TestUserUpdates_WriteOnlyPurposeColumns(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	school := uint(3)
	// 読み込んだ行。どの列も埋めておき、関係ない列が書き込みに混ざれば分かるようにする。
	full := func() *models.User {
		hash := "reset-hash"
		return &models.User{
			ID: 9, Email: "a@example.com", Name: "a", Password: "pw", IsAdmin: true, Role: models.UserRoleStaff,
			TargetLevel: "新卒", SchoolName: "学校", SchoolID: &school, OAuthProvider: "saml", OAuthID: "3:x",
			EmailVerifiedAt: &now, PasswordResetTokenHash: &hash, PasswordResetExpiresAt: &now,
			AllowTrainingUse: true, AllowScoutVisibility: true, AllowCollectiveInsight: true,
		}
	}
	cases := []struct {
		name string
		call func(*UserRepository) error
		want []string
	}{
		{"TouchLastLogin", func(r *UserRepository) error { return r.TouchLastLogin(context.Background(), 9, now) },
			[]string{"last_login_at"}},
		{"UpdatePasswordHash", func(r *UserRepository) error {
			_, err := r.UpdatePasswordHash(context.Background(), 9, "old", "new")
			return err
		},
			[]string{"password"}},
		{"RequireEmailReVerification", func(r *UserRepository) error {
			_, err := r.RequireEmailReVerification(context.Background(), 9, "tok", now)
			return err
		}, []string{"email_verification_expires", "email_verification_token", "email_verified_at"}},
		{"MarkEmailVerified", func(r *UserRepository) error {
			_, err := r.MarkEmailVerified(context.Background(), 9, "tok", now)
			return err
		},
			[]string{"email_verification_expires", "email_verification_token", "email_verified_at"}},
		{"SetPasswordResetToken", func(r *UserRepository) error {
			_, err := r.SetPasswordResetToken(context.Background(), 9, "h", now)
			return err
		}, []string{"password_reset_expires_at", "password_reset_token_hash"}},
		{"CompletePasswordReset", func(r *UserRepository) error {
			_, err := r.CompletePasswordReset(context.Background(), 9, "h", "new", now)
			return err
		}, []string{"admin_token_not_before", "password", "password_reset_expires_at", "password_reset_token_hash", "user_token_not_before"}},
		{"UpdateProfile", func(r *UserRepository) error { _, err := r.UpdateProfile(context.Background(), full()); return err },
			[]string{"certifications_acquired", "certifications_in_progress", "name", "school_id", "school_name", "target_level"}},
		{"AdminUpdateUser", func(r *UserRepository) error { _, err := r.AdminUpdateUser(context.Background(), full()); return err },
			[]string{"is_admin", "name", "role", "school_name", "target_level"}},
		{"LinkSAMLIdentity（確認済み）", func(r *UserRepository) error {
			_, err := r.LinkSAMLIdentity(context.Background(), full(), false)
			return err
		},
			[]string{"name", "oauth_id", "oauth_provider", "school_id"}},
		{"LinkSAMLIdentity（未確認・認証情報を消す）", func(r *UserRepository) error {
			_, err := r.LinkSAMLIdentity(context.Background(), full(), true)
			return err
		}, []string{"email_verification_expires", "email_verification_token", "email_verified_at", "name", "oauth_id",
			"oauth_provider", "password", "password_reset_expires_at", "password_reset_token_hash", "school_id"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, rec := newRecordingDB(t)
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			if err := tc.call(NewUserRepository(db)); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			assertUserUpdateOmitsTrainingConsent(t, rec)
			updates := rec.find("UPDATE `users` SET")
			if len(updates) != 1 {
				t.Fatalf("users の UPDATE が %d 本（1本のはず）: %v", len(updates), updates)
			}
			want := append(slices.Clone(tc.want), "updated_at")
			slices.Sort(want)
			if got := updatedColumns(updates[0]); !slices.Equal(got, want) {
				t.Errorf("書いた列 = %v, want %v\nSQL: %s", got, want, updates[0])
			}
		})
	}
}

func TestWithdraw_DoesNotWriteTrainingConsent(t *testing.T) {
	db, mock, rec := newRecordingDB(t)
	mock.MatchExpectationsInOrder(false)
	mock.ExpectBegin()
	// 最初の SELECT（users の取得）。順不同なので、どの SELECT もこの行か空の行を返す。
	mock.ExpectQuery("users").WillReturnRows(
		sqlmock.NewRows([]string{"id", "email", "allow_training_use", "allow_scout_visibility"}).
			AddRow(9, "a@example.com", true, true))
	for range 10 {
		mock.ExpectQuery("any").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}
	for range 10 {
		mock.ExpectExec("any").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectCommit()

	build := func(u *models.User, _ []string) models.WithdrawnUser {
		return models.WithdrawnUser{UserID: u.ID, PurgeAfter: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	}
	if err := NewUserWithdrawalRepository(db).Withdraw(9, time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC), build); err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	assertUserUpdateOmitsTrainingConsent(t, rec)
}
