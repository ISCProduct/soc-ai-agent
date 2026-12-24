package organization_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/organization"

	mysqlDriver "github.com/go-sql-driver/mysql"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// SOCAIAGENT-987: 同じドメインを2つの学園に同時に保存しても、通るのは1件だけ。
// 確認と保存の間に別の保存が割り込まないことを、実際の MySQL で確かめる。TEST_MYSQL_DSN が無ければスキップ。

func openEmailDomainRaceMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL の同時保存のテストをスキップします")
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
	name := fmt.Sprintf("email_domain_race_987_%x", suffix)
	if _, err := admin.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE `" + name + "`")
		_ = admin.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	db, err := gorm.Open(gormMySQL.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	// テスト用の使い捨てデータベースにだけ、モデルどおりの表を作る（本番のスキーマ変更ではない）
	if err := db.AutoMigrate(&models.Organization{}, &models.School{}); err != nil {
		t.Fatalf("表の作成: %v", err)
	}
	return db
}

func ptr[T any](v T) *T { return &v }

func TestEmailDomains_ConcurrentSaveOnlyOneWins_MySQL(t *testing.T) {
	db := openEmailDomainRaceMySQL(t)
	ctx := context.Background()
	orgs := organization.NewOrganizationService(repositories.NewOrganizationRepository(db))

	const rounds = 20
	for i := range rounds {
		a := models.Organization{Name: "学園A", Slug: fmt.Sprintf("a-%d", i), Status: models.OrgStatusActive, Plan: models.OrgPlanFree}
		b := models.Organization{Name: "学園B", Slug: fmt.Sprintf("b-%d", i), Status: models.OrgStatusActive, Plan: models.OrgPlanFree}
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
		domain := fmt.Sprintf("org-%d.example.ac.jp", i)
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		for j, id := range []uint{a.ID, b.ID} {
			wg.Go(func() {
				<-start
				_, errs[j] = orgs.Update(ctx, id, organization.UpdateOrganizationInput{EmailDomains: ptr([]string{domain})})
			})
		}
		close(start)
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("round %d: 通ったのが1件でない errA=%v errB=%v", i, errs[0], errs[1])
		}
		for _, err := range errs {
			if err != nil && !errors.Is(err, organization.ErrEmailDomainTaken) {
				t.Fatalf("round %d: 拒否の理由が違う: %v", i, err)
			}
		}
	}
}

// 同じ学園の「名前だけの更新」と「ドメインの保存」を同時に行っても、両方の変更が残る（Codex レビュー Major）。
func TestEmailDomains_ConcurrentNameUpdateKeepsDomains_MySQL(t *testing.T) {
	db := openEmailDomainRaceMySQL(t)
	ctx := context.Background()
	orgs := organization.NewOrganizationService(repositories.NewOrganizationRepository(db))

	const rounds = 20
	for i := range rounds {
		a := models.Organization{Name: "学園A", Slug: fmt.Sprintf("n-%d", i), Status: models.OrgStatusActive, Plan: models.OrgPlanFree}
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
		domain := fmt.Sprintf("name-%d.example.ac.jp", i)
		newName := fmt.Sprintf("学園A-%d", i)
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		wg.Go(func() {
			<-start
			_, errs[0] = orgs.Update(ctx, a.ID, organization.UpdateOrganizationInput{EmailDomains: ptr([]string{domain})})
		})
		wg.Go(func() {
			<-start
			_, errs[1] = orgs.Update(ctx, a.ID, organization.UpdateOrganizationInput{Name: ptr(newName)})
		})
		close(start)
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("round %d: errs=%v", i, errs)
		}
		var got models.Organization
		if err := db.First(&got, a.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.Name != newName || got.EmailDomains != domain {
			t.Fatalf("round %d: name=%q domains=%q, want %q / %q", i, got.Name, got.EmailDomains, newName, domain)
		}
	}
}

// SOCAIAGENT-989: 別々の学園の学校に同じドメインを同時に保存しても、通るのは1件だけ（学校の保存も学園と同じロックを取る）。
func TestEmailDomains_ConcurrentSchoolSaveOnlyOneWins_MySQL(t *testing.T) {
	db := openEmailDomainRaceMySQL(t)
	ctx := context.Background()
	orgs := organization.NewOrganizationService(repositories.NewOrganizationRepository(db))

	const rounds = 20
	for i := range rounds {
		a := models.Organization{Name: "学園A", Slug: fmt.Sprintf("sa-%d", i), Status: models.OrgStatusActive, Plan: models.OrgPlanFree}
		b := models.Organization{Name: "学園B", Slug: fmt.Sprintf("sb-%d", i), Status: models.OrgStatusActive, Plan: models.OrgPlanFree}
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
		sa := models.School{OrganizationID: a.ID, Name: "A1校", Status: models.SchoolStatusActive}
		sb := models.School{OrganizationID: b.ID, Name: "B1校", Status: models.SchoolStatusActive}
		if err := db.Create(&sa).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&sb).Error; err != nil {
			t.Fatal(err)
		}
		domain := fmt.Sprintf("school-%d.example.ac.jp", i)
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		for j, id := range []uint{sa.ID, sb.ID} {
			wg.Go(func() {
				<-start
				_, errs[j] = orgs.UpdateSchool(ctx, id, organization.UpdateSchoolInput{EmailDomains: ptr([]string{domain})})
			})
		}
		close(start)
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("round %d: 通ったのが1件でない errA=%v errB=%v", i, errs[0], errs[1])
		}
		for _, err := range errs {
			if err != nil && !errors.Is(err, organization.ErrEmailDomainTaken) {
				t.Fatalf("round %d: 重複以外のエラー %v", i, err)
			}
		}
	}
}
