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
	authsvc "Backend/internal/services/auth"
	"Backend/internal/services/organization"
	"Backend/internal/services/samlsso"

	mysqlDriver "github.com/go-sql-driver/mysql"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// SOCAIAGENT-985: 同じドメインを同時に保存しても、通るのは1件だけ（学園どうし・学園と学校の SAML の両方向）。
// 確認と保存の間に別の保存が割り込まないことを、実際の MySQL で確かめる。TEST_MYSQL_DSN が無ければスキップ。

func openLoginRaceMySQL(t *testing.T) *gorm.DB {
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
	name := fmt.Sprintf("login_race_985_%x", suffix)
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
	if err := db.AutoMigrate(&models.Organization{}, &models.School{}, &models.SchoolSAMLConfig{}); err != nil {
		t.Fatalf("表の作成: %v", err)
	}
	return db
}

func ptr[T any](v T) *T { return &v }

// race は2つの保存を同時に始め、それぞれのエラーを返す。
func race(a, b func() error) (error, error) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	var errA, errB error
	wg.Add(2)
	go func() { defer wg.Done(); <-start; errA = a() }()
	go func() { defer wg.Done(); <-start; errB = b() }()
	close(start)
	wg.Wait()
	return errA, errB
}

func TestLoginSettings_ConcurrentSaveOnlyOneWins_MySQL(t *testing.T) {
	db := openLoginRaceMySQL(t)
	ctx := context.Background()
	orgRepo := repositories.NewOrganizationRepository(db)
	orgs := organization.NewOrganizationService(orgRepo)
	schoolRepo := repositories.NewSchoolRepository(db)
	saml := samlsso.NewService(repositories.NewSchoolSAMLConfigRepository(db), schoolRepo, authsvc.NewOAuthCodeStore(nil), func() string { return "https://sp.test" })

	const rounds = 20
	for i := range rounds {
		a := models.Organization{Name: "学園A", Slug: fmt.Sprintf("a-%d", i), Status: models.OrgStatusActive, Plan: models.OrgPlanFree, LoginMethod: models.OrgLoginNone}
		b := models.Organization{Name: "学園B", Slug: fmt.Sprintf("b-%d", i), Status: models.OrgStatusActive, Plan: models.OrgPlanFree, LoginMethod: models.OrgLoginNone}
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
		school := models.School{OrganizationID: b.ID, Name: fmt.Sprintf("学校%d", i)}
		if err := db.Create(&school).Error; err != nil {
			t.Fatal(err)
		}

		// 学園どうし: 同じドメインを2つの学園に同時に入れる
		domain := fmt.Sprintf("org-%d.example.ac.jp", i)
		errA, errB := race(
			func() error {
				_, err := orgs.Update(ctx, a.ID, organization.UpdateOrganizationInput{EmailDomains: ptr([]string{domain})})
				return err
			},
			func() error {
				_, err := orgs.Update(ctx, b.ID, organization.UpdateOrganizationInput{EmailDomains: ptr([]string{domain})})
				return err
			},
		)
		if (errA == nil) == (errB == nil) {
			t.Fatalf("学園どうし round %d: 通ったのが1件でない errA=%v errB=%v", i, errA, errB)
		}
		for _, err := range []error{errA, errB} {
			if err != nil && !errors.Is(err, organization.ErrEmailDomainTaken) {
				t.Fatalf("学園どうし round %d: 拒否の理由が違う: %v", i, err)
			}
		}

		// 学園と学校の SAML: Microsoft の学園と学校の SAML に、同じドメインを同時に入れる
		msDomain := fmt.Sprintf("ms-%d.example.ac.jp", i)
		tenant := fmt.Sprintf("%08d-0000-4000-8000-000000000000", i)
		errOrg, errSAML := race(
			func() error {
				_, err := orgs.Update(ctx, a.ID, organization.UpdateOrganizationInput{
					LoginMethod: ptr(models.OrgLoginMicrosoft), EmailDomains: ptr([]string{msDomain}), EntraTenantID: ptr(tenant),
				})
				return err
			},
			func() error {
				return saml.SaveConfig(ctx, &models.SchoolSAMLConfig{
					SchoolID: school.ID, Status: models.SAMLStatusDisabled, StudentValues: "student", AllowedEmailDomains: msDomain,
				})
			},
		)
		if (errOrg == nil) == (errSAML == nil) {
			t.Fatalf("学園と SAML round %d: 通ったのが1件でない errOrg=%v errSAML=%v", i, errOrg, errSAML)
		}
		if errOrg != nil && !errors.Is(errOrg, organization.ErrEmailDomainTaken) {
			t.Fatalf("学園と SAML round %d: 学園の拒否の理由が違う: %v", i, errOrg)
		}
		if errSAML != nil && !errors.Is(errSAML, samlsso.ErrDomainUsedByMicrosoft) {
			t.Fatalf("学園と SAML round %d: SAML の拒否の理由が違う: %v", i, errSAML)
		}
	}
}
