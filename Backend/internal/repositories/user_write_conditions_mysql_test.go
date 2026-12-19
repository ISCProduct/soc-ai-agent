package repositories

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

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
