package auth

import (
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

// SOCAIAGENT-1046: しばらくログインしていない利用者は、パスワードでのログインでメールの再確認を求められる。
// 再確認を済ませたら、次のログインからは再確認を求めない（以前は最終ログイン時刻が古いままで、再確認が繰り返された）。
// 実際の MySQL で、ログイン → 再確認 → ログインの流れを本物のリポジトリで確かめる。

// seedInactiveUser は、最終ログインが lastLogin、メールの確認が verified の利用者を作る（nil は未設定）。
func seedInactiveUser(t *testing.T, db *gorm.DB, email string, lastLogin, verified *time.Time) *models.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	u := &models.User{OrganizationID: 1, Email: email, Name: "u", Password: string(hash),
		Role: models.UserRoleStudent, EmailVerifiedAt: verified, LastLoginAt: lastLogin}
	if err := db.Create(u).Error; err != nil {
		t.Fatalf("ユーザーの作成: %v", err)
	}
	return u
}

func daysAgo(d int) *time.Time {
	v := time.Now().Add(-time.Duration(d) * 24 * time.Hour)
	return &v
}

func TestLogin_ReVerificationIsNotRepeatedMySQL(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	app, other := openUserRaceMySQL(t)
	jobs := &mailJobsSpy{}
	svc := NewAuthService(repositories.NewUserRepository(app), &pendingRepoAuthStub{}, nil)
	svc.SetJobEnqueuer(jobs)
	login := func(email string) (*AuthResponse, error) {
		return svc.Login(LoginRequest{Email: email, Password: "password123"}, 0)
	}

	t.Run("再確認を済ませたら、次のログインでは求めない", func(t *testing.T) {
		user := seedInactiveUser(t, app, "loop@example.com", daysAgo(11), daysAgo(30))

		// 11 日ぶりのログインは再確認になる
		if resp, err := login(user.Email); err == nil || err.Error() != "re_verification_required" || resp != nil {
			t.Fatalf("1 回目: resp=%+v err=%v", resp, err)
		}
		got := reloadUser(t, other, user.ID)
		if got.EmailVerifiedAt != nil || got.EmailVerificationToken == "" {
			t.Fatalf("再確認の印が付いていない: verified_at=%v token_empty=%v", got.EmailVerifiedAt, got.EmailVerificationToken == "")
		}
		// 確認を済ませる前のログインは、今までどおり通さない
		if resp, err := login(user.Email); err == nil || err.Error() != "email_not_verified" || resp != nil {
			t.Fatalf("確認前: resp=%+v err=%v", resp, err)
		}

		// メールのリンクで再確認を済ませる
		if err := svc.VerifyEmail(got.EmailVerificationToken); err != nil {
			t.Fatalf("再確認: %v", err)
		}

		// 次のログインでは再確認を求めず、トークンを出して最終ログイン時刻を書く
		resp, err := login(user.Email)
		if err != nil || resp == nil || resp.UserToken == "" {
			t.Fatalf("再確認の後のログイン: resp=%+v err=%v", resp, err)
		}
		after := reloadUser(t, other, user.ID)
		if after.LastLoginAt == nil || time.Since(*after.LastLoginAt) > time.Minute {
			t.Errorf("最終ログイン時刻を書いていない: %v", after.LastLoginAt)
		}
		// その次のログインも通る
		if resp, err := login(user.Email); err != nil || resp == nil {
			t.Fatalf("その次のログイン: resp=%+v err=%v", resp, err)
		}
		if jobs.reVerifications != 1 {
			t.Errorf("再確認のメールは 1 通のはず: %d", jobs.reVerifications)
		}
	})

	t.Run("再確認を済ませていなければ、今までどおり求める", func(t *testing.T) {
		// 最後の確認（30 日前）も最終ログイン（11 日前）も古い
		user := seedInactiveUser(t, app, "stale@example.com", daysAgo(11), daysAgo(30))
		if resp, err := login(user.Email); err == nil || err.Error() != "re_verification_required" || resp != nil {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
	})

	t.Run("確認が最終ログインより新しくても、10 日以上前なら求める", func(t *testing.T) {
		user := seedInactiveUser(t, app, "both-old@example.com", daysAgo(12), daysAgo(11))
		if resp, err := login(user.Email); err == nil || err.Error() != "re_verification_required" || resp != nil {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
	})

	t.Run("最近ログインしていれば求めない", func(t *testing.T) {
		user := seedInactiveUser(t, app, "recent@example.com", daysAgo(1), daysAgo(30))
		if resp, err := login(user.Email); err != nil || resp == nil {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
	})

	t.Run("まだ一度もログインしていなければ、今までどおり求めない", func(t *testing.T) {
		user := seedInactiveUser(t, app, "first@example.com", nil, daysAgo(30))
		if resp, err := login(user.Email); err != nil || resp == nil {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
	})
}
