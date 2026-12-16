package repositories

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// SOCAIAGENT-968 のレビュー: 用途ごとの更新の条件（読んだ後に状態が変わったら書かない／書く時点の値を見る）を、
// 実 MySQL で確かめる。0 件なら false を返すことも、ここで確かめる。

func newUserWriteMySQL(t *testing.T) (*UserRepository, func(models.User) models.User, func(uint) models.User) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "user_write")
	// テスト用の使い捨てデータベースにだけ、モデルどおりの表を作る（本番のスキーマ変更ではない）
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatal(err)
	}
	n := 0
	create := func(u models.User) models.User {
		n++
		u.OrganizationID = 1
		u.Email = strings.Repeat("u", n) + "@example.com"
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		return u
	}
	load := func(id uint) models.User {
		var u models.User
		if err := db.First(&u, id).Error; err != nil {
			t.Fatal(err)
		}
		return u
	}
	return NewUserRepository(db), create, load
}

func TestTouchLastLogin_RequiresSamePasswordAndLiveRowMySQL(t *testing.T) {
	repo, create, load := newUserWriteMySQL(t)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	withdrawn := now.Add(-time.Hour)
	cases := []struct {
		name string
		user models.User
		hash string
		want bool
	}{
		{"確かめたハッシュのまま", models.User{Password: "h1"}, "h1", true},
		{"読んだ後にパスワードが替わった", models.User{Password: "h2"}, "h1", false},
		{"読んだ後に退会した", models.User{Password: "h1", WithdrawnAt: &withdrawn}, "h1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := create(tc.user)
			ok, err := repo.TouchLastLogin(context.Background(), u.ID, tc.hash, now)
			if err != nil || ok != tc.want {
				t.Fatalf("ok=%v err=%v, want %v", ok, err, tc.want)
			}
			if got := load(u.ID); (got.LastLoginAt != nil) != tc.want {
				t.Errorf("last_login_at = %v", got.LastLoginAt)
			}
		})
	}
}

func TestMarkEmailVerified_ChecksExpiryInSQLMySQL(t *testing.T) {
	repo, create, load := newUserWriteMySQL(t)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	cases := []struct {
		name    string
		expires *time.Time
		want    bool
	}{
		{"期限切れ（1秒前）", at(-time.Second), false},
		{"期限ちょうど", at(0), false},
		{"期限内（1秒後）", at(time.Second), true},
		{"期限なし", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := create(models.User{EmailVerificationToken: "tok", EmailVerificationExpires: tc.expires})
			ok, err := repo.MarkEmailVerified(context.Background(), u.ID, "tok", now)
			if err != nil || ok != tc.want {
				t.Fatalf("ok=%v err=%v, want %v", ok, err, tc.want)
			}
			if got := load(u.ID); (got.EmailVerifiedAt != nil) != tc.want {
				t.Errorf("email_verified_at = %v", got.EmailVerifiedAt)
			}
		})
	}
}

func TestLinkSAMLIdentity_UsesValuesAtWriteTimeMySQL(t *testing.T) {
	repo, create, load := newUserWriteMySQL(t)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	readSchool, laterSchool := uint(7), uint(9)

	t.Run("読んだ後に入った名前・学校を上書きしない", func(t *testing.T) {
		// 読んだ時点では空だった（サービスは埋めるつもりで Fill* を渡す）が、書く前にプロフィールで入った
		u := create(models.User{Name: "後から入れた名前", SchoolID: &laterSchool})
		ok, err := repo.LinkSAMLIdentity(context.Background(), u.ID, repository.SAMLLink{
			OAuthProvider: "saml", OAuthID: "7:abc", FillName: "IdP の名前", FillSchoolID: &readSchool})
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		got := load(u.ID)
		if got.Name != "後から入れた名前" || got.SchoolID == nil || *got.SchoolID != laterSchool {
			t.Errorf("name=%q school=%v（書く時点の値を残す）", got.Name, got.SchoolID)
		}
		if got.OAuthProvider != "saml" || got.OAuthID != "7:abc" {
			t.Errorf("結びついていない: %q %q", got.OAuthProvider, got.OAuthID)
		}
	})

	t.Run("空なら埋める", func(t *testing.T) {
		u := create(models.User{})
		if ok, err := repo.LinkSAMLIdentity(context.Background(), u.ID, repository.SAMLLink{
			OAuthProvider: "saml", OAuthID: "7:def", FillName: "IdP の名前", FillSchoolID: &readSchool}); err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		got := load(u.ID)
		if got.Name != "IdP の名前" || got.SchoolID == nil || *got.SchoolID != readSchool {
			t.Errorf("name=%q school=%v", got.Name, got.SchoolID)
		}
	})

	t.Run("読んだ時点で未確認なら、書く前に確認済みになっていても認証情報を消す", func(t *testing.T) {
		verifiedLater := now.Add(-time.Minute)
		hash := "reset-hash"
		u := create(models.User{Password: "attacker-hash", EmailVerifiedAt: &verifiedLater, EmailVerificationToken: "tok",
			PasswordResetTokenHash: &hash, PasswordResetExpiresAt: &now})
		if ok, err := repo.LinkSAMLIdentity(context.Background(), u.ID, repository.SAMLLink{
			OAuthProvider: "saml", OAuthID: "7:ghi", ResetCredentials: true, VerifiedAt: now}); err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		got := load(u.ID)
		if got.Password != "" || got.EmailVerificationToken != "" || got.PasswordResetTokenHash != nil || got.PasswordResetExpiresAt != nil {
			t.Errorf("認証情報が残った: password_empty=%v token=%q reset=%v", got.Password == "", got.EmailVerificationToken, got.PasswordResetTokenHash)
		}
		if got.EmailVerifiedAt == nil || !got.EmailVerifiedAt.Equal(verifiedLater) {
			t.Errorf("確認済みの時刻 = %v, want %v のまま", got.EmailVerifiedAt, verifiedLater)
		}
	})

	t.Run("退会していれば書かず false", func(t *testing.T) {
		withdrawn := now
		u := create(models.User{WithdrawnAt: &withdrawn})
		ok, err := repo.LinkSAMLIdentity(context.Background(), u.ID, repository.SAMLLink{OAuthProvider: "saml", OAuthID: "7:jkl"})
		if err != nil || ok {
			t.Fatalf("ok=%v err=%v, want false", ok, err)
		}
		if got := load(u.ID); got.OAuthID != "" {
			t.Errorf("退会した行に書いた: %q", got.OAuthID)
		}
	})
}
