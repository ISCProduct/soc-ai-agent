package repositories

import (
	"Backend/internal/models"
	"Backend/internal/terms"
	"Backend/migrations"
	"context"
	"os"
	"reflect"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

func TestTermsConsentMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "terms_consent")
	exec := func(sql string) {
		t.Helper()
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	const version = 20261221083444
	src, err := iofs.New(os.DirFS("../../migrations"), ".")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	previousVersion, err := src.Prev(version)
	if err != nil {
		t.Fatal(err)
	}
	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("SELECT DATABASE()").Scan(&config.DBName).Error; err != nil {
		t.Fatal(err)
	}
	config.ParseTime = true
	sqlDB, err := migrations.Open(config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	// 本番と同じ golang-migrate 経路で、develop 適用済みの状態から一つ進める。
	migrator, err := migrations.New(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if err := migrator.Force(int(previousVersion)); err != nil {
		t.Fatal(err)
	}
	migration := func(step int, expectedVersion uint) {
		t.Helper()
		if err := migrator.Steps(step); err != nil {
			t.Fatal(err)
		}
		got, dirty, err := migrator.Version()
		if err != nil || dirty || got != expectedVersion {
			t.Fatalf("migration version=%d dirty=%t err=%v, want %d", got, dirty, err, expectedVersion)
		}
	}
	exec("CREATE TABLE users (id BIGINT UNSIGNED PRIMARY KEY, role VARCHAR(20), is_admin BOOLEAN, is_guest BOOLEAN, withdrawn_at DATETIME NULL)")
	exec("CREATE TABLE company_users (id BIGINT UNSIGNED PRIMARY KEY, disabled_at DATETIME NULL, password VARCHAR(64))")
	exec("INSERT INTO users VALUES (1, 'student', 0, 0, NULL), (2, 'staff', 0, 0, NULL), (3, 'student', 0, 1, NULL)")
	exec("INSERT INTO company_users VALUES (1, NULL, 'hash')")
	migration(1, version)
	exec("UPDATE users SET terms_initial_pending = TRUE WHERE id = 1")

	ctx := context.Background()
	repo := NewTermsConsentRepository(db)
	v1 := terms.Versions{Terms: "2026-12-16", Privacy: terms.PrivacyVersion}
	v2 := terms.Versions{Terms: "2026-12-17", Privacy: terms.PrivacyVersion}
	assertRequired := func(subject string, id uint, versions terms.Versions, expected bool) {
		t.Helper()
		required, err := repo.NeedsConsent(ctx, subject, id, versions, true)
		if err != nil || required != expected {
			t.Fatalf("NeedsConsent(%s, %d, %+v) = %t, %v; want %t", subject, id, versions, required, err, expected)
		}
	}
	rows := func() []models.TermsConsent {
		t.Helper()
		var result []models.TermsConsent
		if err := db.Order("id").Find(&result).Error; err != nil {
			t.Fatal(err)
		}
		return result
	}
	assertRequired(models.TermsSubjectUser, 1, v1, true)
	assertRequired(models.TermsSubjectUser, 2, v1, false)
	assertRequired(models.TermsSubjectUser, 3, v1, false)
	if required, err := repo.NeedsConsent(ctx, models.TermsSubjectUser, 1, v1, false); err != nil || !required {
		t.Fatalf("再同意を止めても新規OAuthの利用前に同意を求める: %t, %v", required, err)
	}

	if err := repo.Record(ctx, models.TermsSubjectUser, 1, v1); err != nil {
		t.Fatal(err)
	}
	first := rows()
	if len(first) != 2 || first[0].ConsentedAt.IsZero() || !first[0].ConsentedAt.Equal(first[1].ConsentedAt) {
		t.Fatalf("初回の同意は同じ日時で2文書を保存する: %+v", first)
	}
	if err := repo.Record(ctx, models.TermsSubjectUser, 1, v1); err != nil {
		t.Fatal(err)
	}
	if latest := rows(); !reflect.DeepEqual(first, latest) {
		t.Fatalf("再送が履歴を変更した: %+v", latest)
	}
	assertRequired(models.TermsSubjectUser, 1, v1, false)
	assertRequired(models.TermsSubjectUser, 1, v2, true)
	if required, err := repo.NeedsConsent(ctx, models.TermsSubjectUser, 1, v2, false); err != nil || required {
		t.Fatalf("初回同意後は設定オフの間、改定による再同意を求めない: %t, %v", required, err)
	}
	assertRequired(models.TermsSubjectCompanyUser, 1, v1, true)
	if required, err := repo.NeedsConsent(ctx, models.TermsSubjectCompanyUser, 1, v1, false); err != nil || required {
		t.Fatalf("再同意を止めた企業はゲートしない: %t, %v", required, err)
	}

	if err := repo.Record(ctx, models.TermsSubjectUser, 1, v2); err != nil {
		t.Fatal(err)
	}
	if err := repo.Record(ctx, models.TermsSubjectCompanyUser, 1, v1); err != nil {
		t.Fatal(err)
	}
	assertRequired(models.TermsSubjectUser, 1, v2, false)
	assertRequired(models.TermsSubjectCompanyUser, 1, v1, false)
	if latest := rows(); len(latest) != 5 || !reflect.DeepEqual(first, latest[:2]) {
		t.Fatalf("改定時は改定した文書だけを追加して過去の記録を保持する: %+v", latest)
	}
	migration(-1, previousVersion)
	if db.Migrator().HasTable(&models.TermsConsent{}) {
		t.Fatal("down 後に同意テーブルが残っている")
	}
	if db.Migrator().HasColumn(&models.User{}, "terms_initial_pending") {
		t.Fatal("down 後に初回同意状態の列が残っている")
	}
	migration(1, version)
}
