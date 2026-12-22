package repositories

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
)

// SOCAIAGENT-968 のレビュー（Nit）: CompletePasswordReset の期限の条件を、サービスを通さず repository で確かめる。
// サービス（ResetPassword）が先に期限を見ているので、サービス経由のテストでは repository の条件を外しても落ちない。
func TestCompletePasswordReset_ExpiredTokenIsNotAppliedMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "pw_reset_expiry")
	// テスト用の使い捨てデータベースにだけ、モデルどおりの表を作る（本番のスキーマ変更ではない）
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	hash := "reset-hash"
	newUser := func(email string, expires time.Time) models.User {
		u := models.User{OrganizationID: 1, Email: email, Name: "学生", Password: "old-hash",
			PasswordResetTokenHash: &hash, PasswordResetExpiresAt: &expires}
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		return u
	}
	repo := NewUserRepository(db)

	cases := []struct {
		name    string
		expires time.Time
		want    bool
	}{
		{"期限切れ（1秒前）", now.Add(-time.Second), false},
		{"期限ちょうど", now, false},
		{"期限内（1秒後）", now.Add(time.Second), true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := newUser(strings.Repeat("x", i+1)+"@example.com", tc.expires)
			ok, err := repo.CompletePasswordReset(context.Background(), u.ID, hash, "new-hash", now)
			if err != nil {
				t.Fatal(err)
			}
			if ok != tc.want {
				t.Errorf("確定した = %v, want %v", ok, tc.want)
			}
			var got models.User
			if err := db.First(&got, u.ID).Error; err != nil {
				t.Fatal(err)
			}
			wantPassword := "old-hash"
			if tc.want {
				wantPassword = "new-hash"
			}
			if got.Password != wantPassword {
				t.Errorf("password = %q, want %q", got.Password, wantPassword)
			}
		})
	}
}
