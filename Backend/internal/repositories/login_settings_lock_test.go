package repositories

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"Backend/internal/models"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// SOCAIAGENT-985: 同じドメインは1つの方式にしか設定できない。確認と保存の間に別の保存が割り込むと
// 両方通ってしまうので、学園の保存と学校の SAML の保存は、同じロック（学園の全行の FOR UPDATE）を
// 取ってから同じトランザクションの中で読む・確かめる・保存する。sqlmock でクエリの順番を固定する。

func newLoginLockTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db, mock
}

var (
	lockQuery     = regexp.QuoteMeta("SELECT id FROM organizations ORDER BY id FOR UPDATE")
	orgsQuery     = regexp.QuoteMeta("SELECT * FROM `organizations` WHERE email_domains <> '' OR entra_tenant_id IS NOT NULL ORDER BY id ASC")
	samlCfgsQuery = regexp.QuoteMeta("SELECT * FROM `school_saml_configs` WHERE allowed_email_domains <> '' ORDER BY school_id")
	errConflict   = errors.New("conflict")
)

func TestOrganizationRepository_UpdateWithLoginSettingsCheck(t *testing.T) {
	tests := []struct {
		name     string
		checkErr error
	}{
		{name: "ロック → 学園・SAML の読み込み → 確認 → 保存 → コミット"},
		{name: "確認で拒否したら保存せずロールバック", checkErr: errConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newLoginLockTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(lockQuery).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
			mock.ExpectQuery(orgsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "email_domains", "login_method"}).AddRow(2, "b.example.ac.jp", "microsoft"))
			mock.ExpectQuery(samlCfgsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "school_id", "allowed_email_domains"}).AddRow(1, 10, "st.example.ac.jp"))
			if tt.checkErr == nil {
				mock.ExpectExec("UPDATE `organizations` SET").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}

			var gotOrgs []models.Organization
			var gotCfgs []models.SchoolSAMLConfig
			org := &models.Organization{ID: 1, Name: "学園A", Slug: "a", LoginMethod: models.OrgLoginMicrosoft, EmailDomains: "a.example.ac.jp"}
			err := NewOrganizationRepository(db).UpdateWithLoginSettingsCheck(context.Background(), org,
				func(orgs []models.Organization, cfgs []models.SchoolSAMLConfig) error {
					gotOrgs, gotCfgs = orgs, cfgs
					return tt.checkErr
				})
			if !errors.Is(err, tt.checkErr) {
				t.Fatalf("err = %v, want %v", err, tt.checkErr)
			}
			if len(gotOrgs) != 1 || gotOrgs[0].EmailDomains != "b.example.ac.jp" || len(gotCfgs) != 1 || gotCfgs[0].AllowedEmailDomains != "st.example.ac.jp" {
				t.Fatalf("確認に渡した値が違う: %+v %+v", gotOrgs, gotCfgs)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSchoolSAMLConfigRepository_SaveWithDomainCheck(t *testing.T) {
	tests := []struct {
		name     string
		checkErr error
	}{
		{name: "ロック → 学園の読み込み → 確認 → 保存 → コミット"},
		{name: "確認で拒否したら保存せずロールバック", checkErr: errConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newLoginLockTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(lockQuery).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
			mock.ExpectQuery(orgsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "email_domains", "login_method"}).AddRow(2, "ms.example.ac.jp", "microsoft"))
			if tt.checkErr == nil {
				mock.ExpectExec("INSERT INTO `school_saml_configs`").WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}

			var gotOrgs []models.Organization
			cfg := &models.SchoolSAMLConfig{SchoolID: 7, Status: models.SAMLStatusDisabled, AllowedEmailDomains: "st.example.ac.jp"}
			err := NewSchoolSAMLConfigRepository(db).SaveWithDomainCheck(context.Background(), cfg, func(orgs []models.Organization) error {
				gotOrgs = orgs
				return tt.checkErr
			})
			if !errors.Is(err, tt.checkErr) {
				t.Fatalf("err = %v, want %v", err, tt.checkErr)
			}
			if len(gotOrgs) != 1 || gotOrgs[0].EmailDomains != "ms.example.ac.jp" {
				t.Fatalf("確認に渡した値が違う: %+v", gotOrgs)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
