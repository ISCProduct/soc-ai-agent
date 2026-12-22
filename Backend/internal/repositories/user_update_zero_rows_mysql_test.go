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

// 実 MySQL で、同じ値・同じ updated_at の書き直し（変更行数 0）を退会と取り違えないことを確かめる（SOCAIAGENT-968 のレビュー）。
// 同じミリ秒内の 2 回目の更新を、updated_at を同じ値で明示して再現する。TEST_MYSQL_DSN が無ければスキップ。
func TestUpdateLiveUser_ZeroRowsAffected_MySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL のテストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "user_zero_rows")
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatal(err)
	}
	live := &models.User{Email: "live@example.com", Name: "同じ名前"}
	withdrawnAt := time.Now()
	gone := &models.User{Email: "gone@example.com", Name: "同じ名前", WithdrawnAt: &withdrawnAt}
	for _, u := range []*models.User{live, gone} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	var stored models.User
	if err := db.First(&stored, live.ID).Error; err != nil {
		t.Fatal(err)
	}
	same := map[string]any{"name": "同じ名前", "updated_at": stored.UpdatedAt}

	// 前提: この接続では、値の変わらない UPDATE の変更行数は 0 になる
	res := db.Model(&models.User{}).Where("id = ?", live.ID).Updates(same)
	if res.Error != nil || res.RowsAffected != 0 {
		t.Fatalf("前提が崩れた: rows=%d err=%v", res.RowsAffected, res.Error)
	}

	r := NewUserRepository(db)
	if ok, err := r.updateLiveUser(context.Background(), live.ID, same); err != nil || !ok {
		t.Fatalf("未退会の行への同じ値の書き直しが失敗扱い: ok=%v err=%v", ok, err)
	}
	if ok, err := r.updateLiveUser(context.Background(), gone.ID, same); err != nil || ok {
		t.Fatalf("退会済みの行が成功扱い: ok=%v err=%v", ok, err)
	}
	// 公開のメソッドでも、退会済みは false のまま
	name := "同じ名前"
	if ok, err := r.AdminUpdateUser(context.Background(), gone.ID, repository.AdminUserChanges{Name: &name}); err != nil || ok {
		t.Fatalf("退会済みの行を更新できた: ok=%v err=%v", ok, err)
	}
}
