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

// 学園の更新はドメインの有無にかかわらず、ロック → 対象の行を読み直す → 学園のドメインを読む → 確認 → 保存、の順に1つの
// トランザクションで行う。先に読んだ古い行で保存しない（ドメインを含まない更新が、別の要求のドメインを消さない）。
func TestOrganizationRepository_UpdateLocked(t *testing.T) {
	lockQuery := regexp.QuoteMeta("SELECT id FROM organizations ORDER BY id FOR UPDATE")
	rowQuery := regexp.QuoteMeta("SELECT * FROM `organizations` WHERE `organizations`.`id` = ? ORDER BY `organizations`.`id` LIMIT ? FOR UPDATE")
	orgsQuery := regexp.QuoteMeta("SELECT * FROM `organizations` WHERE email_domains <> '' ORDER BY id ASC")
	schoolsQuery := regexp.QuoteMeta("SELECT * FROM `schools` WHERE email_domains <> '' ORDER BY id ASC")
	errConflict := errors.New("conflict")
	tests := []struct {
		name     string
		applyErr error
	}{
		{name: "ロック → 行の読み直し → 学園の読み込み → 確認 → 保存 → コミット"},
		{name: "確認で拒否したら保存せずロールバック", applyErr: errConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newEmailDomainLockTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(lockQuery).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
			// 別の要求が保存したばかりのドメインが入った最新の行
			mock.ExpectQuery(rowQuery).WithArgs(1, 1).
				WillReturnRows(sqlmock.NewRows([]string{"id", "name", "slug", "email_domains"}).AddRow(1, "学園A", "a", "a.example.ac.jp"))
			mock.ExpectQuery(orgsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "email_domains"}).AddRow(1, "a.example.ac.jp").AddRow(2, "b.example.ac.jp"))
			mock.ExpectQuery(schoolsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "organization_id", "email_domains"}).AddRow(7, 2, "b1.example.ac.jp"))
			if tt.applyErr == nil {
				mock.ExpectExec("UPDATE `organizations` SET").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}

			var gotOrgs []models.Organization
			var gotSchools []models.School
			org, err := NewOrganizationRepository(db).UpdateLocked(context.Background(), 1,
				func(o *models.Organization, orgs []models.Organization, schools []models.School) error {
					if o.EmailDomains != "a.example.ac.jp" {
						t.Errorf("読み直した行ではない: %+v", o)
					}
					o.Name = "学園A2"
					gotOrgs, gotSchools = orgs, schools
					return tt.applyErr
				})
			if !errors.Is(err, tt.applyErr) {
				t.Fatalf("err = %v, want %v", err, tt.applyErr)
			}
			if tt.applyErr == nil && (org == nil || org.Name != "学園A2" || org.EmailDomains != "a.example.ac.jp") {
				t.Fatalf("保存した学園 = %+v", org)
			}
			if len(gotOrgs) != 2 || len(gotSchools) != 1 {
				t.Fatalf("確認に渡した値が違う: %+v", gotOrgs)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// SOCAIAGENT-989: 学校の保存も、学園の保存と同じロックを先に取ってから、最新の学校の行と学園・学校のドメインを読む。
func TestOrganizationRepository_UpdateSchoolLocked(t *testing.T) {
	lockQuery := regexp.QuoteMeta("SELECT id FROM organizations ORDER BY id FOR UPDATE")
	rowQuery := regexp.QuoteMeta("SELECT * FROM `schools` WHERE `schools`.`id` = ? ORDER BY `schools`.`id` LIMIT ? FOR UPDATE")
	orgsQuery := regexp.QuoteMeta("SELECT * FROM `organizations` WHERE email_domains <> '' ORDER BY id ASC")
	schoolsQuery := regexp.QuoteMeta("SELECT * FROM `schools` WHERE email_domains <> '' ORDER BY id ASC")
	errConflict := errors.New("conflict")
	tests := []struct {
		name     string
		applyErr error
	}{
		{name: "ロック → 学校の読み直し → 学園・学校の読み込み → 確認 → 保存 → コミット"},
		{name: "確認で拒否したら保存せずロールバック", applyErr: errConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newEmailDomainLockTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(lockQuery).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
			mock.ExpectQuery(rowQuery).WithArgs(7, 1).
				WillReturnRows(sqlmock.NewRows([]string{"id", "organization_id", "name", "email_domains"}).AddRow(7, 2, "B1校", "b1.example.ac.jp"))
			mock.ExpectQuery(orgsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "email_domains"}).AddRow(1, "a.example.ac.jp"))
			mock.ExpectQuery(schoolsQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "organization_id", "email_domains"}).AddRow(7, 2, "b1.example.ac.jp"))
			if tt.applyErr == nil {
				mock.ExpectExec("UPDATE `schools` SET").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}

			school, err := NewOrganizationRepository(db).UpdateSchoolLocked(context.Background(), 7,
				func(sc *models.School, orgs []models.Organization, schools []models.School) error {
					if sc.EmailDomains != "b1.example.ac.jp" || len(orgs) != 1 || len(schools) != 1 {
						t.Errorf("読み直した行・確認に渡した値が違う: %+v %+v %+v", sc, orgs, schools)
					}
					sc.Name = "B1校2"
					return tt.applyErr
				})
			if !errors.Is(err, tt.applyErr) {
				t.Fatalf("err = %v, want %v", err, tt.applyErr)
			}
			if tt.applyErr == nil && (school == nil || school.Name != "B1校2") {
				t.Fatalf("保存した学校 = %+v", school)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
