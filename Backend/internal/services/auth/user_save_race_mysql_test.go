package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

// SOCAIAGENT-968: ログインは users の行を読んでから書く。その間に別の処理（パスワード再設定の確定・退会）が
// 書いた列を、ログインの書き込みが読んだ時点の値で戻さないことを、実際の MySQL と別の接続で確かめる。

// interleavingUserRepo は、ログインが行を読んだ直後に、別の接続で hook を実行する。
type interleavingUserRepo struct {
	*repositories.UserRepository
	hook func()
}

func (r *interleavingUserRepo) GetUserByEmail(email string) (*models.User, error) {
	u, err := r.UserRepository.GetUserByEmail(email)
	if err == nil && u != nil && r.hook != nil {
		r.hook()
	}
	return u, err
}

// openUserRaceMySQL は使い捨てのデータベースに users 表を作り、2本の別の接続（ログイン用・割り込み用）を返す。
func openUserRaceMySQL(t *testing.T) (app, other *gorm.DB) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	cfg, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("TEST_MYSQL_DSN の解析に失敗: %v", err)
	}
	cfg.DBName = ""
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatalf("MySQL 管理接続: %v", err)
	}
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("user_save_race_%x", suffix)
	if _, err := admin.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		_ = admin.Close()
		t.Fatalf("テスト用データベースの作成: %v", err)
	}
	// 作った直後に後片付けを登録する。この後の接続が失敗して t.Fatalf で止まっても、データベースを残さない。
	// t.Cleanup は後に登録したものから動くので、各接続を閉じてからデータベースを消す（SOCAIAGENT-1051）
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE `" + name + "`")
		_ = admin.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	open := func() *gorm.DB {
		db, err := gorm.Open(gormMySQL.New(gormMySQL.Config{DSN: cfg.FormatDSN()}),
			&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatalf("GORM 接続: %v", err)
		}
		sqlDB, _ := db.DB()
		t.Cleanup(func() { _ = sqlDB.Close() })
		return db
	}
	app, other = open(), open()
	// テスト用の使い捨てデータベースにだけ、モデルどおりの users 表を作る（本番のスキーマ変更ではない）
	if err := app.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("users 表の作成: %v", err)
	}
	return app, other
}

func TestLogin_DoesNotRollBackConcurrentWritesMySQL(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	app, other := openUserRaceMySQL(t)

	newHash, err := bcrypt.GenerateFromPassword([]byte("new-password-456"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	// cost を変えて、再ハッシュの経路（MinCost）と通常の経路（bcryptCost）の両方で確かめる
	for _, cost := range []int{bcrypt.MinCost, bcryptCost} {
		t.Run(fmt.Sprintf("再設定の確定/cost=%d", cost), func(t *testing.T) {
			user := seedLoginUser(t, app, cost, fmt.Sprintf("reset%d@example.com", cost))
			// ログインが読む行には、まだ有効な再設定トークンがある。消すのは割り込み（再設定の確定）だけ。
			// こうしないと、ログインが古い値を書き戻してもトークンは元から無く、下の検査が失敗し得ない（レビュー指摘）
			setResetToken(t, app, user.ID, fmt.Sprintf("reset-token-%d", cost), time.Now().Add(time.Hour))
			revokedAt := time.Now().Truncate(time.Second)
			repo := &interleavingUserRepo{UserRepository: repositories.NewUserRepository(app), hook: func() {
				// 別の接続で、再設定を確定する（新しいパスワード・トークンの消去・発行済みトークンの失効）
				if err := other.Exec(`UPDATE users SET password = ?, password_reset_token_hash = NULL,
					password_reset_expires_at = NULL, admin_token_not_before = ?, user_token_not_before = ? WHERE id = ?`,
					string(newHash), revokedAt, revokedAt, user.ID).Error; err != nil {
					t.Fatalf("割り込みの書き込み: %v", err)
				}
			}}

			// 古いパスワードで確かめたログインには、トークンを出さない
			resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).Login(
				LoginRequest{Email: user.Email, Password: "password123"}, 0)
			if err == nil || resp != nil {
				t.Fatalf("読んだ後にパスワードが替わったのにログインできた: resp=%+v err=%v", resp, err)
			}

			got := reloadUser(t, other, user.ID)
			if got.Password != string(newHash) {
				t.Errorf("再設定したパスワードが、ログインの書き込みで戻った")
			}
			if got.PasswordResetTokenHash != nil || got.PasswordResetExpiresAt != nil {
				t.Errorf("使い終わった再設定トークンが、ログインの書き込みで戻った: %v", got.PasswordResetTokenHash)
			}
			if got.UserTokenNotBefore == nil || !got.UserTokenNotBefore.Equal(revokedAt) ||
				got.AdminTokenNotBefore == nil || !got.AdminTokenNotBefore.Equal(revokedAt) {
				t.Errorf("発行済みトークンの失効時刻が、ログインの書き込みで戻った: user=%v admin=%v",
					got.UserTokenNotBefore, got.AdminTokenNotBefore)
			}
			if (got.LastLoginAt == nil) != (user.LastLoginAt == nil) ||
				(got.LastLoginAt != nil && got.LastLoginAt.Sub(*user.LastLoginAt).Abs() >= time.Second) {
				t.Errorf("ログインを確定していないのに、最終ログイン時刻を書いた: %v（元は %v）", got.LastLoginAt, user.LastLoginAt)
			}
		})
	}

	t.Run("退会", func(t *testing.T) {
		user := seedLoginUser(t, app, bcryptCost, "withdraw@example.com")
		withdrawnAt := time.Now().Truncate(time.Second)
		anonymized := fmt.Sprintf("withdrawn+%d@deleted.invalid", user.ID)
		repo := &interleavingUserRepo{UserRepository: repositories.NewUserRepository(app), hook: func() {
			if err := other.Exec(`UPDATE users SET withdrawn_at = ?, email = ?, password = '', is_admin = 0 WHERE id = ?`,
				withdrawnAt, anonymized, user.ID).Error; err != nil {
				t.Fatalf("割り込みの書き込み: %v", err)
			}
		}}

		resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).Login(
			LoginRequest{Email: user.Email, Password: "password123"}, 0)
		if err == nil || resp != nil {
			t.Fatalf("読んだ後に退会したのにログインできた: resp=%+v err=%v", resp, err)
		}

		got := reloadUser(t, other, user.ID)
		if got.WithdrawnAt == nil || got.Email != anonymized || got.Password != "" {
			t.Errorf("退会の書き込みが、ログインの書き込みで戻った: withdrawn_at=%v email=%q password_empty=%v",
				got.WithdrawnAt, got.Email, got.Password == "")
		}
	})
}

// sameInstantLoginRepo は、ログインの確定の直前に、別の接続で同じ時刻の確定を書く。
// 同じミリ秒に同時に走り、先に終わったもう 1 本のログインを再現する。
type sameInstantLoginRepo struct {
	*repositories.UserRepository
	other     *gorm.DB
	updatedAt time.Time
}

func (r *sameInstantLoginRepo) TouchLastLogin(ctx context.Context, id uint, hash string, at time.Time) (bool, error) {
	if err := r.other.Exec("UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?", at, r.updatedAt, id).Error; err != nil {
		return false, err
	}
	return r.UserRepository.TouchLastLogin(ctx, id, hash, at)
}

// SOCAIAGENT-968 のレビュー: 正しいパスワードで同時にログインすると、2 本目の確定は最終ログイン時刻も
// updated_at も同じ値になり、変更行数は 0 になる。これで 401 にしない（パスワードも退会状態も変わっていない）。
// 実行のタイミングに頼らず、updated_at を固定して、先に終わったもう 1 本の書き込みを別の接続で入れる。
func TestLogin_ConcurrentSameInstantLoginSucceedsMySQL(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	app, other := openUserRaceMySQL(t)
	fixed := time.Now().Truncate(time.Millisecond)
	app.NowFunc = func() time.Time { return fixed }

	user := seedLoginUser(t, app, bcryptCost, "same-instant@example.com")
	repo := &sameInstantLoginRepo{UserRepository: repositories.NewUserRepository(app), other: other, updatedAt: fixed}
	resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).Login(
		LoginRequest{Email: user.Email, Password: "password123"}, 0)
	if err != nil || resp == nil {
		t.Fatalf("正しいパスワードの同時ログインが失敗した: resp=%+v err=%v", resp, err)
	}
	if resp.UserToken == "" {
		t.Errorf("トークンが出ていない")
	}
}

// 再設定は、トークンが一致し期限内の行でだけ確定する。使い終わった・期限切れのトークンでは確定しない。
func TestResetPassword_TokenMustBeUnusedAndUnexpiredMySQL(t *testing.T) {
	app, other := openUserRaceMySQL(t)
	svc := NewAuthService(repositories.NewUserRepository(app), &pendingRepoAuthStub{}, nil)

	t.Run("使い終わったトークンでは2回目を確定しない", func(t *testing.T) {
		user := seedLoginUser(t, app, bcryptCost, "used@example.com")
		setResetToken(t, app, user.ID, "used-token", time.Now().Add(time.Hour))
		if err := svc.ResetPassword("used-token", "first-password-1"); err != nil {
			t.Fatalf("1回目: %v", err)
		}
		if err := svc.ResetPassword("used-token", "second-password-2"); err != ErrPasswordResetTokenInvalid {
			t.Fatalf("2回目の err = %v, want ErrPasswordResetTokenInvalid", err)
		}
		got := reloadUser(t, other, user.ID)
		if bcrypt.CompareHashAndPassword([]byte(got.Password), []byte("first-password-1")) != nil {
			t.Errorf("使い終わったトークンでパスワードが変わった")
		}
	})

	t.Run("期限切れのトークンでは確定しない", func(t *testing.T) {
		user := seedLoginUser(t, app, bcryptCost, "expired@example.com")
		setResetToken(t, app, user.ID, "expired-token", time.Now().Add(-time.Minute))
		if err := svc.ResetPassword("expired-token", "new-password-123"); err != ErrPasswordResetTokenInvalid {
			t.Fatalf("err = %v, want ErrPasswordResetTokenInvalid", err)
		}
		if got := reloadUser(t, other, user.ID); got.Password != user.Password {
			t.Errorf("期限切れのトークンでパスワードが変わった")
		}
	})

	t.Run("読んだ後に別の処理が使ったトークンでは確定しない", func(t *testing.T) {
		user := seedLoginUser(t, app, bcryptCost, "raced@example.com")
		setResetToken(t, app, user.ID, "raced-token", time.Now().Add(time.Hour))
		repo := repositories.NewUserRepository(app)
		// 読んだ時点では有効。その後、別の接続で同じトークンの再設定が先に確定した
		if _, err := repo.GetUserByPasswordResetTokenHash(context.Background(), hashPasswordResetToken("raced-token")); err != nil {
			t.Fatal(err)
		}
		if err := other.Exec(`UPDATE users SET password = 'winner', password_reset_token_hash = NULL,
			password_reset_expires_at = NULL WHERE id = ?`, user.ID).Error; err != nil {
			t.Fatal(err)
		}
		ok, err := repo.CompletePasswordReset(context.Background(), user.ID,
			hashPasswordResetToken("raced-token"), "loser", time.Now())
		if err != nil || ok {
			t.Fatalf("CompletePasswordReset = %v, %v; want false, nil", ok, err)
		}
		if got := reloadUser(t, other, user.ID); got.Password != "winner" {
			t.Errorf("先に確定した再設定を上書きした")
		}
	})
}

func seedLoginUser(t *testing.T, db *gorm.DB, cost int, email string) *models.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), cost)
	if err != nil {
		t.Fatal(err)
	}
	verified := time.Now().Add(-time.Hour)
	lastLogin := time.Now().Add(-time.Hour)
	u := &models.User{OrganizationID: 1, Email: email, Name: "u", Password: string(hash),
		Role: models.UserRoleStudent, EmailVerifiedAt: &verified, LastLoginAt: &lastLogin}
	if err := db.Create(u).Error; err != nil {
		t.Fatalf("ユーザーの作成: %v", err)
	}
	return u
}

func setResetToken(t *testing.T, db *gorm.DB, userID uint, token string, expires time.Time) {
	t.Helper()
	if err := db.Exec("UPDATE users SET password_reset_token_hash = ?, password_reset_expires_at = ? WHERE id = ?",
		hashPasswordResetToken(token), expires, userID).Error; err != nil {
		t.Fatal(err)
	}
}

func reloadUser(t *testing.T, db *gorm.DB, id uint) *models.User {
	t.Helper()
	var u models.User
	if err := db.First(&u, id).Error; err != nil {
		t.Fatalf("ユーザーの再読込: %v", err)
	}
	return &u
}
