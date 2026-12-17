// Package repotest は、本物のリポジトリを使うテストのための DB を用意する。
// コントローラー・サービスは gorm を import しない決まり（internal/layering）なので、gorm を使う部品はここに置く。
package repotest

import (
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ClosedDB は接続を閉じた DB を返す。本物のリポジトリに渡すと、どのクエリも
// database/sql の「sql: database is closed」で失敗する（DB 障害の再現。SOCAIAGENT-967）。
// サービスやリポジトリをモックせず、Controller → Service → Repository を本番と同じ経路で通すために使う。
func ClosedDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectClose()
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	return db
}
