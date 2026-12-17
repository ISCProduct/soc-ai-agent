package repositories

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
)

// 実 MySQL で、通知の設定の false を保存して読み直す（SOCAIAGENT-603、#3064 のレビュー）。
// GORM の default タグがあると、Create のとき false が既定値の true に置き換わる。sqlmock やフェイクでは
// GORM と DB の既定値の組み合わせを通らず、見逃したため、本物のテーブル（マイグレーションの SQL）で確かめる。
func TestNotificationSettingsMySQL_falseを保存できる(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "notif_settings")
	files, err := filepath.Glob("../../migrations/*_create_notification_settings.up.sql")
	if err != nil || len(files) != 1 {
		t.Fatalf("マイグレーションが見つからない: %v %v", files, err)
	}
	ddl, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("マイグレーションの読み込みに失敗: %v", err)
	}
	if err := db.Exec(string(ddl)).Error; err != nil {
		t.Fatalf("テーブルの作成に失敗: %v", err)
	}
	repo := NewNotificationRepository(db)
	ctx := context.Background()
	save := func(dayBefore, sameDay, email bool) {
		t.Helper()
		s := &models.NotificationSetting{UserID: 7, ScheduleDayBefore: dayBefore, ScheduleSameDay: sameDay, ScheduleEmail: email, UpdatedAt: time.Now()}
		if err := repo.SaveNotificationSettings(ctx, s); err != nil {
			t.Fatalf("保存に失敗: %v", err)
		}
	}
	check := func(label string, dayBefore, sameDay, email bool) {
		t.Helper()
		got, err := repo.NotificationSettings(ctx, 7)
		if err != nil {
			t.Fatalf("%s: 読み込みに失敗: %v", label, err)
		}
		if got.ScheduleDayBefore != dayBefore || got.ScheduleSameDay != sameDay || got.ScheduleEmail != email {
			t.Fatalf("%s: 前日=%v 当日=%v メール=%v, want %v %v %v", label,
				got.ScheduleDayBefore, got.ScheduleSameDay, got.ScheduleEmail, dayBefore, sameDay, email)
		}
	}

	check("行が無いときは初期値", true, true, false)
	save(false, false, true)
	check("新しく作るとき、false は false のまま", false, false, true)
	save(true, true, true)
	check("オンに上書き", true, true, true)
	save(false, false, false)
	check("3項目とも false で上書き", false, false, false)
}
