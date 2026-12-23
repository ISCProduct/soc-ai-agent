package repositories

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// SOCAIAGENT-1051: 担当校に限られる管理者の編集は、担当校かを確かめたときの所属（学園・学校）のままの行にだけ書く。
// 実際の MySQL で、所属が変わった・退会した・所属を条件にしない（制限の無い管理者）場合を確かめる。

func newAdminScopeMySQLRepo(t *testing.T) (*UserRepository, func(id uint) models.User) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "admin_scope")
	// テスト用の使い捨てデータベースにだけ、モデルどおりの users 表を作る（本番のスキーマ変更ではない）
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("users 表の作成: %v", err)
	}
	reload := func(id uint) models.User {
		t.Helper()
		var u models.User
		if err := db.First(&u, id).Error; err != nil {
			t.Fatal(err)
		}
		return u
	}
	return NewUserRepository(db), reload
}

func uintPtr(v uint) *uint { return &v }

func TestAdminUpdateUserMySQL_所属を条件にした保存(t *testing.T) {
	repo, reload := newAdminScopeMySQLRepo(t)
	ctx := context.Background()
	newName := func(s string) *string { return &s }

	// seed は学園 1・学校 5 の利用者を作る（schoolID が nil なら学校なし）。
	seed := func(t *testing.T, schoolID *uint) models.User {
		t.Helper()
		u := models.User{Email: t.Name() + "@example.com", Name: "元の名前", OrganizationID: 1, SchoolID: schoolID}
		if err := repo.db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		return u
	}
	scope := func(org uint, school *uint) *repository.AdminUserScope {
		return &repository.AdminUserScope{OrganizationID: org, SchoolID: school}
	}

	t.Run("所属がそのままなら書く", func(t *testing.T) {
		u := seed(t, uintPtr(5))
		ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Name: newName("新しい名前"), Scope: scope(1, uintPtr(5))})
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if got := reload(u.ID).Name; got != "新しい名前" {
			t.Errorf("name=%q", got)
		}
	})

	t.Run("学校なしの所属も条件にできる", func(t *testing.T) {
		u := seed(t, nil)
		ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Name: newName("新しい名前"), Scope: scope(1, nil)})
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if got := reload(u.ID).Name; got != "新しい名前" {
			t.Errorf("name=%q", got)
		}
	})

	changed := []struct {
		name  string
		apply map[string]any
	}{
		{"学校が変わった", map[string]any{"school_id": 6}},
		{"学校が外れた", map[string]any{"school_id": nil}},
		{"学園が変わった", map[string]any{"organization_id": 2}},
	}
	for _, c := range changed {
		t.Run(c.name+"ら書かず ErrUserScopeChanged", func(t *testing.T) {
			u := seed(t, uintPtr(5))
			// 担当校かを確かめた後に、別の処理が所属を変えた
			if err := repo.db.Model(&models.User{}).Where("id = ?", u.ID).Updates(c.apply).Error; err != nil {
				t.Fatal(err)
			}
			ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Name: newName("新しい名前"), Scope: scope(1, uintPtr(5))})
			if ok || !errors.Is(err, repository.ErrUserScopeChanged) {
				t.Fatalf("ok=%v err=%v", ok, err)
			}
			if got := reload(u.ID).Name; got != "元の名前" {
				t.Errorf("書いてしまった: name=%q", got)
			}
		})
	}

	t.Run("学校のある利用者に、学校なしの条件では書かない", func(t *testing.T) {
		u := seed(t, uintPtr(5))
		ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Name: newName("新しい名前"), Scope: scope(1, nil)})
		if ok || !errors.Is(err, repository.ErrUserScopeChanged) {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
	})

	t.Run("書く項目が無くても所属を確かめる", func(t *testing.T) {
		u := seed(t, uintPtr(5))
		if ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Scope: scope(1, uintPtr(5))}); err != nil || !ok {
			t.Fatalf("そのまま: ok=%v err=%v", ok, err)
		}
		if ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Scope: scope(1, uintPtr(6))}); ok || !errors.Is(err, repository.ErrUserScopeChanged) {
			t.Fatalf("変わった: ok=%v err=%v", ok, err)
		}
	})

	t.Run("同じ値の書き直しでも、所属がそのままなら書けた扱い", func(t *testing.T) {
		u := seed(t, uintPtr(5))
		// 変更行数が 0 になる（値が変わらない）書き込みを、同じミリ秒に収まるよう続けて 2 回
		for i := range 2 {
			ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Name: newName("元の名前"), Scope: scope(1, uintPtr(5))})
			if err != nil || !ok {
				t.Fatalf("%d 回目: ok=%v err=%v", i+1, ok, err)
			}
		}
	})

	t.Run("退会していたら false で、所属の変化とは言わない", func(t *testing.T) {
		u := seed(t, uintPtr(5))
		if err := repo.db.Model(&models.User{}).Where("id = ?", u.ID).Update("withdrawn_at", time.Now()).Error; err != nil {
			t.Fatal(err)
		}
		ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Name: newName("新しい名前"), Scope: scope(1, uintPtr(5))})
		if ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
	})

	t.Run("所属を条件にしない（制限の無い管理者）なら、所属が変わっていても書く", func(t *testing.T) {
		u := seed(t, uintPtr(5))
		if err := repo.db.Model(&models.User{}).Where("id = ?", u.ID).Update("school_id", 6).Error; err != nil {
			t.Fatal(err)
		}
		ok, err := repo.AdminUpdateUser(ctx, u.ID, repository.AdminUserChanges{Name: newName("新しい名前")})
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if got := reload(u.ID).Name; got != "新しい名前" {
			t.Errorf("name=%q", got)
		}
	})
}
