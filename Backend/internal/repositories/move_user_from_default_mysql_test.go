package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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

// notMovedTables は移さない表と理由。今は無い（api_call_logs も移す。ユーザーの判断・案B）。
var notMovedTables = map[string]string{}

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

	// 本選考の面接（SOCAIAGENT-911）は user_id を持たず、応募経由で移す
	for i, uid := range []uint{student.ID, other.ID} {
		appID := 9100 + i
		if err := db.Exec("INSERT INTO user_application_statuses (id, user_id) VALUES (?, ?)", appID, uid).Error; err != nil {
			t.Fatalf("応募を入れられない: %v", err)
		}
		if err := db.Exec("INSERT INTO selection_interviews (application_id, organization_id, stage, meeting_provider) VALUES (?, ?, 'first', 'zoom')", appID, models.DefaultOrganizationID).Error; err != nil {
			t.Fatalf("本選考の面接を入れられない: %v", err)
		}
	}

	repo := NewOrganizationRepository(db)
	// 一括コマンドの dry-run の件数は、移し替えで動く表を全部数える（organization_memberships は利用者ごとに1行なので除く）
	counts, err := repo.CountUserScopedRows(ctx, student.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if table != "organization_memberships" && counts[table] != 1 {
			t.Errorf("dry-run の件数 %s = %d, want 1（数えていない表がある）", table, counts[table])
		}
	}
	if counts["selection_interviews"] != 1 {
		t.Errorf("dry-run の件数 selection_interviews = %d, want 1", counts["selection_interviews"])
	}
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
	var siOrgs []uint
	db.Raw("SELECT organization_id FROM selection_interviews ORDER BY application_id").Scan(&siOrgs)
	if len(siOrgs) != 2 || siOrgs[0] != org.ID || siOrgs[1] != models.DefaultOrganizationID {
		t.Errorf("本選考の面接の organization_id = %v, want [%d %d]", siOrgs, org.ID, models.DefaultOrganizationID)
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

// api_call_logs の付け替えで費用の合計が変わらないこと（ユーザーの判断・案B）。
// api_call_log_daily は24ヶ月より古い明細を畳んで明細を消した合計で、利用者の ID を持たない。
// 残っている明細だけを移し、畳んだ分はそのまま残す。集計の定義は既存の RollupBatch だけを使う。
func TestOrganizationRepository_MoveUserFromDefault_APICallLogCost_MySQL(t *testing.T) {
	db, _ := openMigratedMySQL(t)
	ctx := context.Background()
	org := models.Organization{Name: "学園A", Slug: "a", Status: models.OrgStatusActive, Plan: models.OrgPlanFree}
	if err := db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	var students []models.User
	for i := range 6 {
		u := models.User{Email: fmt.Sprintf("s%d@a.example.ac.jp", i), Name: "学生", OrganizationID: models.DefaultOrganizationID}
		if err := NewUserRepository(db).CreateUser(&u); err != nil {
			t.Fatal(err)
		}
		students = append(students, u)
	}
	other := models.User{Email: "o@gmail.com", Name: "別の学生", OrganizationID: models.DefaultOrganizationID}
	if err := NewUserRepository(db).CreateUser(&other); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.AddDate(-3, 0, 0) // 保持期間（24ヶ月）より古い
	logs := NewAPICallLogRepository(db)
	add := func(uid uint, at time.Time, cost float64) {
		t.Helper()
		def := models.DefaultOrganizationID
		if err := logs.Create(&models.APICallLog{Model: "m", Feature: "chat", Provider: "openai", TotalTokens: 10,
			CostUSD: cost, CalledAt: at, UserID: &uid, OrganizationID: &def}); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range students {
		add(u.ID, old, 1)
		add(u.ID, now.AddDate(0, -1, 0), 2)
		add(u.ID, now, 3)
	}
	add(other.ID, old, 10)
	add(other.ID, now, 20)

	// 合計（明細＋日次）。組織ごと
	total := func(orgID uint) float64 {
		var raw, daily float64
		db.Raw("SELECT IFNULL(SUM(cost_usd),0) FROM api_call_logs WHERE organization_id = ?", orgID).Scan(&raw)
		db.Raw("SELECT IFNULL(SUM(cost_usd),0) FROM api_call_log_daily WHERE organization_id = ?", orgID).Scan(&daily)
		return raw + daily
	}
	// 古い明細を先に畳む（本番の定期処理と同じ関数）
	cutoff := now.AddDate(-2, 0, 0)
	if _, ran, err := logs.RollupBatch(ctx, cutoff, 1000); err != nil || !ran {
		t.Fatalf("rollup ran=%v err=%v", ran, err)
	}
	before := total(models.DefaultOrganizationID) + total(org.ID)

	repo := NewOrganizationRepository(db)
	if moved, err := repo.MoveUserFromDefault(ctx, students[0].ID, org.ID, nil); err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	// 移し先には、移した学生の残っている明細だけが付く（畳んだ3年前の分は既定組織の日次に残る）
	if got := total(org.ID); got != 5 {
		t.Fatalf("移し先の合計 = %v, want 5", got)
	}
	if after := total(models.DefaultOrganizationID) + total(org.ID); after != before {
		t.Fatalf("元の組織＋移し先の合計が変わった: before=%v after=%v", before, after)
	}
	// 残りの学生は、日次へ畳む定期処理と同時に移す（二重に数えない・取りこぼさない）
	var wg sync.WaitGroup
	for _, u := range students[1:] {
		wg.Go(func() {
			if _, err := repo.MoveUserFromDefault(ctx, u.ID, org.ID, nil); err != nil {
				t.Errorf("move: %v", err)
			}
		})
	}
	wg.Go(func() {
		if _, _, err := logs.RollupBatch(ctx, now.AddDate(0, 0, -7), 2); err != nil {
			t.Errorf("rollup: %v", err)
		}
	})
	wg.Wait()

	if after := total(models.DefaultOrganizationID) + total(org.ID); after != before {
		t.Fatalf("元の組織＋移し先の合計が変わった: before=%v after=%v", before, after)
	}
	// 同時に畳まれた明細は、畳まれた時点の組織の日次に入る。どちらかに1回だけ数えられていればよい
	var movedRaw int64
	db.Raw("SELECT COUNT(*) FROM api_call_logs a JOIN users u ON u.id = a.user_id WHERE u.organization_id = ? AND a.organization_id <> ?", org.ID, org.ID).Scan(&movedRaw)
	if movedRaw != 0 {
		t.Fatalf("移した学生の明細が %d 件、移し先に付いていない", movedRaw)
	}
	// 別の学生の明細は既定組織のまま
	var otherOrg []uint
	db.Raw("SELECT DISTINCT organization_id FROM api_call_logs WHERE user_id = ?", other.ID).Scan(&otherOrg)
	if len(otherOrg) != 1 || otherOrg[0] != models.DefaultOrganizationID {
		t.Fatalf("別の学生の明細の組織 = %v", otherOrg)
	}
	// 移し先の明細を全部畳むと、日次の合計が明細と一致する
	var rawA float64
	db.Raw("SELECT IFNULL(SUM(cost_usd),0) FROM api_call_logs WHERE organization_id = ?", org.ID).Scan(&rawA)
	var dailyBefore float64
	db.Raw("SELECT IFNULL(SUM(cost_usd),0) FROM api_call_log_daily WHERE organization_id = ?", org.ID).Scan(&dailyBefore)
	if _, ran, err := logs.RollupBatch(ctx, now.Add(time.Hour), 1000); err != nil || !ran {
		t.Fatalf("rollup ran=%v err=%v", ran, err)
	}
	var dailyA float64
	db.Raw("SELECT IFNULL(SUM(cost_usd),0) FROM api_call_log_daily WHERE organization_id = ?", org.ID).Scan(&dailyA)
	if dailyA != dailyBefore+rawA {
		t.Fatalf("移し先の日次 = %v, want 明細 %v + 既存の日次 %v", dailyA, rawA, dailyBefore)
	}
}
