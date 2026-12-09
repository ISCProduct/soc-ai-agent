package main

import (
	"database/sql/driver"
	"testing"

	"Backend/internal/crypto"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// capture は UPDATE に渡された値を取り出す（暗号化済みの値を、本番の読み取り経路と同じ鍵で復号して確かめるため）。
type capture struct{ got *string }

func (c capture) Match(v driver.Value) bool {
	s, ok := v.(string)
	if ok {
		*c.got = s
	}
	return ok
}

// 平文だけを暗号化し、暗号化済みと判定できない行には触らないこと。書いた値は同じ鍵で復号できること（SOCAIAGENT-903）。
func TestEncryptPlaintextTokens(t *testing.T) {
	const key = "test-key"
	const plain = "gho_example"
	alreadyEncrypted, err := crypto.EncryptToken("gho_already", key)
	if err != nil {
		t.Fatal(err)
	}

	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery("SELECT .* FROM `git_hub_profiles`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_token"}).
			AddRow(1, plain).
			AddRow(2, alreadyEncrypted).
			AddRow(3, "not-a-github-token"))
	var written string
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `git_hub_profiles` SET `access_token`=\\? WHERE id = \\?").
		WithArgs(capture{&written}, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	target, unknown, err := encryptPlaintextTokens(db, key, true)
	if err != nil {
		t.Fatal(err)
	}
	if target != 1 || unknown != 2 {
		t.Fatalf("target=%d unknown=%d, want 1 and 2", target, unknown)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	back, err := crypto.DecryptToken(written, key)
	if err != nil || back != plain {
		t.Fatalf("書いた値を復号できない: back=%q err=%v", back, err)
	}
}
