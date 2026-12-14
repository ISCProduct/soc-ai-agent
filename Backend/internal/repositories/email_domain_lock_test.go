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

// SOCAIAGENT-987: 同じドメインは1つの学園にしか設定できない。確認と保存の間に別の保存が割り込むと
// 両方通ってしまうので、学園の全行の FOR UPDATE を取ってから同じトランザクションの中で読む・確かめる・保存する。
// sqlmock でクエリの順番を固定する。

func newEmailDomainLockTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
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

func TestOrganizationRepository_UpdateWithEmailDomainCheck(t *testing.T) {
	lockQuery := regexp.QuoteMeta("SELECT id FROM organizations ORDER BY id FOR UPDATE")
	orgsQuery := regexp.QuoteMeta("SELECT * FROM `organizations` WHERE email_domains <> '' ORDER BY id ASC")
	errConflict := errors.New("conflict")
	tests := []struct {
		name     string
		checkErr error
	}{
		{name: "ロック → 学園の読み込み → 確認 → 保存 → コミット"},
		{name: "確認で拒否したら保存せずロールバック", checkErr: errConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newEmailDomainLockTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(lockQuery).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
			mock.ExpectQuery(orgsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "email_domains"}).AddRow(2, "b.example.ac.jp"))
			if tt.checkErr == nil {
				mock.ExpectExec("UPDATE `organizations` SET").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}

			var gotOrgs []models.Organization
			org := &models.Organization{ID: 1, Name: "学園A", Slug: "a", EmailDomains: "a.example.ac.jp"}
			err := NewOrganizationRepository(db).UpdateWithEmailDomainCheck(context.Background(), org,
				func(orgs []models.Organization) error {
					gotOrgs = orgs
					return tt.checkErr
				})
			if !errors.Is(err, tt.checkErr) {
				t.Fatalf("err = %v, want %v", err, tt.checkErr)
			}
			if len(gotOrgs) != 1 || gotOrgs[0].EmailDomains != "b.example.ac.jp" {
				t.Fatalf("確認に渡した値が違う: %+v", gotOrgs)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
