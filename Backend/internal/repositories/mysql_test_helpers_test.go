package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// newIsolatedMySQLTestDB は TEST_MYSQL_DSN のサーバーに使い捨てのデータベースを作り、終了時に消す。
// prefix はデータベース名の先頭（テストごとに分けて、並行実行でも衝突しないようにする）。
func newIsolatedMySQLTestDB(t *testing.T, dsn, prefix string) *gorm.DB {
	t.Helper()

	config, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("TEST_MYSQL_DSN の解析に失敗: %v", err)
	}
	config.DBName = ""

	adminDB, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatalf("MySQL管理接続の作成に失敗: %v", err)
	}
	adminDB.SetConnMaxLifetime(time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := adminDB.PingContext(ctx); err != nil {
		_ = adminDB.Close()
		t.Fatalf("MySQLへの接続に失敗: %v", err)
	}

	randomSuffix := make([]byte, 8)
	if _, err := rand.Read(randomSuffix); err != nil {
		_ = adminDB.Close()
		t.Fatalf("テスト用データベース名の生成に失敗: %v", err)
	}
	databaseName := fmt.Sprintf("%s_%x", prefix, randomSuffix)
	if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE `"+databaseName+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		_ = adminDB.Close()
		t.Fatalf("隔離されたテスト用データベースの作成に失敗: %v", err)
	}

	config.DBName = databaseName
	db, err := gorm.Open(gormMySQL.New(gormMySQL.Config{DSN: config.FormatDSN()}), &gorm.Config{})
	if err != nil {
		_, _ = adminDB.ExecContext(context.Background(), "DROP DATABASE `"+databaseName+"`")
		_ = adminDB.Close()
		t.Fatalf("GORM接続の作成に失敗: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("SQL接続の取得に失敗: %v", err)
	}
	sqlDB.SetMaxOpenConns(32)
	sqlDB.SetMaxIdleConns(32)

	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("テスト用DB接続のクローズに失敗: %v", err)
		}
		if _, err := adminDB.ExecContext(context.Background(), "DROP DATABASE `"+databaseName+"`"); err != nil {
			t.Errorf("テスト用データベースの削除に失敗: %v", err)
		}
		if err := adminDB.Close(); err != nil {
			t.Errorf("MySQL管理接続のクローズに失敗: %v", err)
		}
	})

	return db
}
