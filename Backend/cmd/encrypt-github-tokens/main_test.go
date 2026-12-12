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

func newMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db, mock
}

// 平文だけを暗号化し、暗号化済みと判定できない行には触らないこと。書いた値は同じ鍵で復号できること（SOCAIAGENT-903）。
func TestEncryptPlaintextTokens(t *testing.T) {
	const key = "test-key"
	const plain = "gho_example"
	alreadyEncrypted, err := crypto.EncryptToken("gho_already", key)
	if err != nil {
		t.Fatal(err)
	}
	db, mock := newMockDB(t)

	mock.ExpectQuery("SELECT .* FROM `git_hub_profiles`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_token"}).
			AddRow(1, plain).
			AddRow(2, alreadyEncrypted).
			AddRow(3, "not-a-github-token"))
	var written string
	mock.ExpectBegin()
	// 読んだ平文（plain）を条件にして、読んだ後に変わった行を上書きしない
	mock.ExpectExec("UPDATE `git_hub_profiles` SET `access_token`=\\? WHERE id = \\? AND access_token = \\?").
		WithArgs(capture{&written}, sqlmock.AnyArg(), plain).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	target, n, unknown, err := encryptPlaintextTokens(db, key, true)
	if err != nil {
		t.Fatal(err)
	}
	if target != 1 || n != 1 || unknown != 2 {
		t.Fatalf("target=%d written=%d unknown=%d, want 1, 1, 2", target, n, unknown)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	back, err := crypto.DecryptToken(written, key)
	if err != nil || back != plain {
		t.Fatalf("書いた値を復号できない: back=%q err=%v", back, err)
	}
}

// 読んだ後に再連携で値が変わっていたら、古い平文の暗号文で上書きしない（件数は書けなかった扱い）。
func TestEncryptPlaintextTokens_読んだ後に変わった行は上書きしない(t *testing.T) {
	db, mock := newMockDB(t)

	mock.ExpectQuery("SELECT .* FROM `git_hub_profiles`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_token"}).AddRow(1, "gho_old"))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `git_hub_profiles`").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "gho_old").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	target, n, _, err := encryptPlaintextTokens(db, "test-key", true)
	if err != nil {
		t.Fatal(err)
	}
	if target != 1 || n != 0 {
		t.Fatalf("target=%d written=%d, want 1 and 0", target, n)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
