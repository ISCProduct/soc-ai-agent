package repositories

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/domain/repository"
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

// updatedColumns は「UPDATE `users` SET `a`=?,`b`=COALESCE(b,?) WHERE ...」の SET に並ぶ列名を返す。
// 式の中のカンマ（括弧の内側）では区切らない。
func updatedColumns(sql string) []string {
	set, _, _ := strings.Cut(strings.TrimPrefix(sql, "UPDATE `users` SET "), " WHERE ")
	var parts []string
	depth, start := 0, 0
	for i, ch := range set {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, set[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, set[start:])
	var cols []string
	for _, part := range parts {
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
	allProfile := func() repository.ProfileChanges {
		s := func(v string) *string { return &v }
		return repository.ProfileChanges{Name: s("a"), TargetLevel: s("新卒"), SchoolName: s("学校"),
			CertificationsAcquired: s("基本情報"), CertificationsInProgress: s("応用情報"), SetSchoolID: true, SchoolID: &school}
	}
	allAdmin := func() repository.AdminUserChanges {
		s := func(v string) *string { return &v }
		admin := true
		return repository.AdminUserChanges{IsAdmin: &admin, Role: s(models.UserRoleStaff), Name: s("a"), TargetLevel: s("新卒"), SchoolName: s("学校")}
	}
	cases := []struct {
		name string
		call func(*UserRepository) error
		want []string
	}{
		{"TouchLastLogin", func(r *UserRepository) error {
			_, err := r.TouchLastLogin(context.Background(), 9, "pw", now)
			return err
		},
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
		{"UpdateProfile（全項目）", func(r *UserRepository) error {
			_, err := r.UpdateProfile(context.Background(), 9, allProfile())
			return err
		},
			[]string{"certifications_acquired", "certifications_in_progress", "name", "school_id", "school_name", "target_level"}},
		// 空の名前・志望区分と、解決できなかった school_id は書かない
		{"UpdateProfile（学校名と資格だけ）", func(r *UserRepository) error {
			ch := allProfile()
			ch.Name, ch.TargetLevel, ch.SetSchoolID, ch.SchoolID = nil, nil, false, nil
			_, err := r.UpdateProfile(context.Background(), 9, ch)
			return err
		}, []string{"certifications_acquired", "certifications_in_progress", "school_name"}},
		{"AdminUpdateUser（全項目）", func(r *UserRepository) error {
			_, err := r.AdminUpdateUser(context.Background(), 9, allAdmin())
			return err
		},
			[]string{"is_admin", "name", "role", "school_name", "target_level"}},
		// リクエストに名前しか無ければ、権限・ロールは書かない
		{"AdminUpdateUser（名前だけ）", func(r *UserRepository) error {
			name := "b"
			_, err := r.AdminUpdateUser(context.Background(), 9, repository.AdminUserChanges{Name: &name})
			return err
		}, []string{"name"}},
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

// 管理画面の更新で、書く項目が1つも無いときは UPDATE を出さず、未退会の行があるかだけを見る（空の UPDATE は 0 件で、退会と区別できない）。
func TestAdminUpdateUser_NoChangesChecksLiveRow(t *testing.T) {
	db, mock, rec := newRecordingDB(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	ok, err := NewUserRepository(db).AdminUpdateUser(context.Background(), 9, repository.AdminUserChanges{})
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if got := rec.find("UPDATE"); len(got) != 0 {
		t.Errorf("書く項目が無いのに UPDATE を出している: %v", got)
	}
	if got := rec.find("SELECT count(*) FROM `users` WHERE"); len(got) != 1 || !strings.Contains(got[0], "withdrawn_at IS NULL") {
		t.Errorf("未退会の行を数えていない: %v", rec.sqls)
	}
}

// 同じ値を同じミリ秒内に書き直すと MySQL の変更行数は 0 になる。そのときは未退会の行を数え直し、
// 行があれば成功、無ければ（退会済み）失敗にする（SOCAIAGENT-968 のレビュー）。
func TestUserUpdates_ZeroRowsAffectedChecksLiveRow(t *testing.T) {
	name := "同じ名前"
	tests := []struct {
		name   string
		count  int
		wantOK bool
	}{
		{"値が変わらず0件でも、未退会の行があれば成功", 1, true},
		{"退会済み（行が無い）なら失敗", 0, false},
	}
	calls := map[string]func(r *UserRepository) (bool, error){
		"AdminUpdateUser": func(r *UserRepository) (bool, error) {
			return r.AdminUpdateUser(context.Background(), 9, repository.AdminUserChanges{Name: &name})
		},
		"UpdateProfile": func(r *UserRepository) (bool, error) {
			return r.UpdateProfile(context.Background(), 9, repository.ProfileChanges{Name: &name})
		},
		// 同じミリ秒の同時ログインは、最終ログイン時刻も updated_at も同じ値になり 0 件になる
		"TouchLastLogin": func(r *UserRepository) (bool, error) {
			return r.TouchLastLogin(context.Background(), 9, "pw", time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
		},
	}
	for method, call := range calls {
		for _, tt := range tests {
			t.Run(method+"/"+tt.name, func(t *testing.T) {
				db, mock, rec := newRecordingDB(t)
				mock.ExpectBegin()
				mock.ExpectExec("UPDATE").WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectCommit()
				mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tt.count))
				ok, err := call(NewUserRepository(db))
				if err != nil || ok != tt.wantOK {
					t.Fatalf("ok=%v err=%v, want ok=%v", ok, err, tt.wantOK)
				}
				if got := rec.find("SELECT count(*) FROM `users` WHERE"); len(got) != 1 || !strings.Contains(got[0], "withdrawn_at IS NULL") {
					t.Errorf("0 件のあとに未退会の行を数えていない: %v", rec.sqls)
				} else if method == "TouchLastLogin" && !strings.Contains(got[0], "password = ?") {
					// 数え直しでも、確かめたハッシュのままかを見る（読んだ後のパスワード変更を確定にしない）
					t.Errorf("数え直しでパスワードのハッシュを見ていない: %v", got[0])
				}
			})
		}
	}
}

// 1 件以上書けたときは、数え直さない（余計なクエリを出さない）。
func TestUserUpdates_RowsAffectedSkipsCount(t *testing.T) {
	name := "新しい名前"
	db, mock, rec := newRecordingDB(t)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	ok, err := NewUserRepository(db).AdminUpdateUser(context.Background(), 9, repository.AdminUserChanges{Name: &name})
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if got := rec.find("SELECT count(*)"); len(got) != 0 {
		t.Errorf("書けたのに数え直している: %v", got)
	}
}

// SOCAIAGENT-968 のレビュー: 各メソッドの WHERE 条件（読んだ後に状態が変わっていたら書かないための条件）を、
// 本番の SQL で固定する。スタブ側で同じ条件を書き直したテストでは、条件を外しても落ちないため。
func TestUserUpdates_WhereConditions(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	name := "a"
	cases := []struct {
		name string
		call func(*UserRepository) error
		want []string
	}{
		{"TouchLastLogin", func(r *UserRepository) error {
			_, err := r.TouchLastLogin(context.Background(), 9, "pw", now)
			return err
		}, []string{"id = ?", "password = ?", "withdrawn_at IS NULL"}},
		{"UpdatePasswordHash", func(r *UserRepository) error {
			_, err := r.UpdatePasswordHash(context.Background(), 9, "old", "new")
			return err
		}, []string{"id = ?", "password = ?", "withdrawn_at IS NULL"}},
		{"RequireEmailReVerification", func(r *UserRepository) error {
			_, err := r.RequireEmailReVerification(context.Background(), 9, "tok", now)
			return err
		}, []string{"id = ?", "withdrawn_at IS NULL"}},
		{"MarkEmailVerified", func(r *UserRepository) error {
			_, err := r.MarkEmailVerified(context.Background(), 9, "tok", now)
			return err
		}, []string{"id = ?", "email_verification_token = ?", "email_verification_expires IS NULL OR email_verification_expires > ?", "withdrawn_at IS NULL"}},
		{"SetPasswordResetToken", func(r *UserRepository) error {
			_, err := r.SetPasswordResetToken(context.Background(), 9, "h", now)
			return err
		}, []string{"id = ?", "withdrawn_at IS NULL"}},
		{"CompletePasswordReset", func(r *UserRepository) error {
			_, err := r.CompletePasswordReset(context.Background(), 9, "h", "new", now)
			return err
		}, []string{"id = ?", "password_reset_token_hash = ?", "password_reset_expires_at > ?", "withdrawn_at IS NULL"}},
		{"UpdateProfile", func(r *UserRepository) error {
			_, err := r.UpdateProfile(context.Background(), 9, repository.ProfileChanges{Name: &name})
			return err
		}, []string{"id = ?", "withdrawn_at IS NULL"}},
		{"AdminUpdateUser", func(r *UserRepository) error {
			_, err := r.AdminUpdateUser(context.Background(), 9, repository.AdminUserChanges{Name: &name})
			return err
		}, []string{"id = ?", "withdrawn_at IS NULL"}},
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
			updates := rec.find("UPDATE `users` SET")
			if len(updates) != 1 {
				t.Fatalf("users の UPDATE が %d 本（1本のはず）: %v", len(updates), updates)
			}
			_, where, _ := strings.Cut(updates[0], " WHERE ")
			for _, cond := range tc.want {
				if !strings.Contains(where, cond) {
					t.Errorf("WHERE に %q が無い: %s", cond, where)
				}
			}
		})
	}
}
