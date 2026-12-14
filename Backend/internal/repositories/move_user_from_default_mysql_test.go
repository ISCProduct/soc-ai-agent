package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"Backend/internal/models"
	"Backend/migrations"

	mysqlDriver "github.com/go-sql-driver/mysql"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// SOCAIAGENT-988: 既定組織の利用者を学園へ移すと、user_id と organization_id を両方持つ表の行が全部移る。
// 本番と同じマイグレーションで作った表を information_schema から列挙するので、表が増えたらこのテストが気付く。
// TEST_MYSQL_DSN が無ければスキップ。

// notMovedTables は移さない表と理由。
var notMovedTables = map[string]string{
	// 費用の記録。呼んだ時点の学園に付けたままにする（日次の集計 api_call_log_daily と食い違わないように）
	"api_call_logs": "cost",
}

func openMigratedMySQL(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL の移し替えのテストをスキップします")
	}
	cfg, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = ""
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("move_user_988_%x", suffix)
	if _, err := admin.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE `" + name + "`")
		_ = admin.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	cfg.MultiStatements = true
	if err := migrations.Up(cfg.FormatDSN()); err != nil {
		t.Fatalf("マイグレーション: %v", err)
	}
	db, err := gorm.Open(gormMySQL.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	// 下の SET SESSION を全クエリに効かせるため、接続を1本にする
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db, name
}

func TestOrganizationRepository_MoveUserFromDefault_MySQL(t *testing.T) {
	db, schema := openMigratedMySQL(t)
	ctx := context.Background()

	org := models.Organization{Name: "学園A", Slug: "a", Status: models.OrgStatusActive, Plan: models.OrgPlanFree}
	if err := db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	school := models.School{OrganizationID: org.ID, Name: "A1校", Status: models.SchoolStatusActive}
	if err := db.Create(&school).Error; err != nil {
		t.Fatal(err)
	}
	student := models.User{Email: "s1@a.example.ac.jp", Name: "学生", OrganizationID: models.DefaultOrganizationID}
	other := models.User{Email: "s2@a.example.ac.jp", Name: "別の学生", OrganizationID: models.DefaultOrganizationID}
	admin := models.User{Email: "admin@a.example.ac.jp", Name: "管理者", OrganizationID: models.DefaultOrganizationID, IsAdmin: true}
	for _, u := range []*models.User{&student, &other, &admin} {
		if err := NewUserRepository(db).CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}

	var tables []string
	if err := db.Raw(`SELECT c1.TABLE_NAME FROM information_schema.COLUMNS c1
		JOIN information_schema.COLUMNS c2 ON c1.TABLE_SCHEMA = c2.TABLE_SCHEMA AND c1.TABLE_NAME = c2.TABLE_NAME
		WHERE c1.TABLE_SCHEMA = ? AND c1.COLUMN_NAME = 'organization_id' AND c2.COLUMN_NAME = 'user_id'
		ORDER BY 1`, schema).Scan(&tables).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(tables, "chat_messages") || !slices.Contains(tables, "organization_memberships") {
		t.Fatalf("表の列挙がおかしい: %v", tables)
	}
	// 各表に、学生の行と別の学生の行を1つずつ入れる。必須の列は既定値で埋める（テスト用の DB だけ）
	if err := db.Exec("SET SESSION sql_mode = '', SESSION foreign_key_checks = 0").Error; err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if table == "organization_memberships" {
			continue // CreateUser が作った
		}
		for _, uid := range []uint{student.ID, other.ID} {
			if err := db.Exec("INSERT INTO `"+table+"` (user_id, organization_id) VALUES (?, ?)", uid, models.DefaultOrganizationID).Error; err != nil {
				t.Fatalf("%s に入れられない: %v", table, err)
			}
		}
	}

	repo := NewOrganizationRepository(db)
	moved, err := repo.MoveUserFromDefault(ctx, student.ID, org.ID, &school.ID)
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}

	for _, table := range tables {
		var got, otherGot []uint
		db.Raw("SELECT organization_id FROM `"+table+"` WHERE user_id = ?", student.ID).Scan(&got)
		db.Raw("SELECT organization_id FROM `"+table+"` WHERE user_id = ?", other.ID).Scan(&otherGot)
		want := org.ID
		if _, skip := notMovedTables[table]; skip {
			want = models.DefaultOrganizationID
		}
		if len(got) == 0 || slices.ContainsFunc(got, func(v uint) bool { return v != want }) {
			t.Errorf("%s: 学生の行の organization_id = %v, want %d", table, got, want)
		}
		if slices.ContainsFunc(otherGot, func(v uint) bool { return v != models.DefaultOrganizationID }) {
			t.Errorf("%s: 別の学生の行まで移った: %v", table, otherGot)
		}
	}
	var after models.User
	db.First(&after, student.ID)
	if after.OrganizationID != org.ID || after.SchoolID == nil || *after.SchoolID != school.ID {
		t.Fatalf("users が移っていない: org=%d school=%v", after.OrganizationID, after.SchoolID)
	}

	// 既定組織にいない利用者（もう移した利用者）・システム管理者は移さない
	for _, uid := range []uint{student.ID, admin.ID} {
		moved, err := repo.MoveUserFromDefault(ctx, uid, org.ID, nil)
		if err != nil || moved {
			t.Fatalf("user %d: moved=%v err=%v, want 移さない", uid, moved, err)
		}
	}
	var adminAfter models.User
	db.First(&adminAfter, admin.ID)
	if adminAfter.OrganizationID != models.DefaultOrganizationID {
		t.Fatalf("システム管理者が移った: %d", adminAfter.OrganizationID)
	}
}
