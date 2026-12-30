package repositories

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// 保存ロックが接続を1本握ったままでも、同じリポジトリの読み取りが別接続を待たないこと。
// プール上限1で再現する。TEST_MYSQL_DSN が無ければスキップ。
func TestLockRealtimeSaveDoesNotStarveQueryPool(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、保存ロックの接続待ちテストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "rt_save_lock")
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	repo := NewInterviewUtteranceRepository(db)
	t.Cleanup(func() {
		if repo.lockDB != nil && repo.lockDB != sqlDB {
			_ = repo.lockDB.Close()
		}
	})
	unlock, err := repo.LockRealtimeSave(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var n int
	if err := db.WithContext(ctx).Raw("SELECT 1").Scan(&n).Error; err != nil {
		t.Fatalf("ロック保持中の読み取りが接続待ちで止まった: %v", err)
	}
	if n != 1 {
		t.Fatalf("SELECT 1 = %d", n)
	}
}

// ロック用プールが埋まっても、空き接続を際限なく待たずにエラーで返ること（クライアントは同じ発話 ID で再送する）。
func TestLockRealtimeSaveGivesUpWhenLockPoolFull(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、保存ロックのプール上限テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "rt_save_lock_full")
	t.Setenv("DB_REALTIME_LOCK_MAX_CONNS", "1")
	prev := realtimeLockConnWait
	realtimeLockConnWait = 300 * time.Millisecond
	t.Cleanup(func() { realtimeLockConnWait = prev })

	repo := NewInterviewUtteranceRepository(db)
	t.Cleanup(func() {
		if repo.lockDB != nil {
			_ = repo.lockDB.Close()
		}
	})
	unlock, err := repo.LockRealtimeSave(context.Background(), 8)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	start := time.Now()
	if _, err := repo.LockRealtimeSave(context.Background(), 9); err == nil {
		t.Fatal("ロック用プールが埋まっているのに取得できた")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("空き接続待ちが長すぎる: %v", elapsed)
	}
}
