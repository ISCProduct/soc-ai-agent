package repositories

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 問い合わせ(SOCAIAGENT-895)を contact_inquiries へ、入力どおりの値で 1 行挿入することを確かめる。
func TestContactInquiryRepository_Create(t *testing.T) {
	db, mock := newCompanyEntryRepoTestDB(t)
	uid := uint(7)
	q := &models.ContactInquiry{UserID: &uid, Category: models.ContactCategoryDisclosure, Name: "合成 太郎", Email: "taro@example.com", Body: "開示してください"}

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `contact_inquiries` \\(`user_id`,`category`,`name`,`email`,`body`,`created_at`\\)").
		WithArgs(uid, "disclosure", "合成 太郎", "taro@example.com", "開示してください", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(5, 1))
	mock.ExpectCommit()

	if err := NewContactInquiryRepository(db).Create(context.Background(), q); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if q.ID != 5 {
		t.Errorf("採番された ID を戻していない: %d", q.ID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

// GORM の既定ロガーは、INSERT の失敗や遅延時に値を埋め込んだ SQL を出す。
// 問い合わせの名前・メールアドレス・本文がログへ出ないことを確かめる（SOCAIAGENT-895 のレビュー P1）。
func TestContactInquiryRepository_Create_DoesNotLogInput(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	var buf bytes.Buffer
	// 本番の既定ロガーと同じく、失敗した SQL を出すロガー（Info にして成功分も出させる）
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.New(log.New(&buf, "", 0), logger.Config{LogLevel: logger.Info})})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}
	q := &models.ContactInquiry{Category: models.ContactCategoryGeneral, Name: "合成 花子", Email: "hanako-secret@example.com", Body: "本文ひみつ"}

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `contact_inquiries`").WillReturnError(errors.New("Error 1406: Data too long"))
	mock.ExpectRollback()

	if err := NewContactInquiryRepository(db).Create(context.Background(), q); err == nil {
		t.Fatal("保存失敗をエラーにしていない")
	}
	logged := buf.String()
	if !strings.Contains(logged, "INSERT INTO `contact_inquiries`") {
		t.Fatalf("失敗した SQL がログに出ていない（検証の前提が崩れている）: %q", logged)
	}
	for _, secret := range []string{"合成 花子", "hanako-secret@example.com", "本文ひみつ"} {
		if strings.Contains(logged, secret) {
			t.Errorf("ログに入力値 %q が出ている: %q", secret, logged)
		}
	}
}

// 未ログインの問い合わせだけを、作成から古い順に上限件数まで消す（SOCAIAGENT-895）。
// ログイン中の問い合わせは退会の物理削除で消すので、ここでは消さない。
func TestContactInquiryRepository_DeleteExpired(t *testing.T) {
	cutoff := time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		limit   int
		mock    func(sqlmock.Sqlmock)
		want    int64
		wantErr bool
	}{
		{
			name:  "未ログインで cutoff より古い行を上限まで消す",
			limit: 1000,
			mock: func(m sqlmock.Sqlmock) {
				m.ExpectBegin()
				m.ExpectExec("DELETE FROM `contact_inquiries` WHERE user_id IS NULL AND created_at < \\? ORDER BY id LIMIT \\?").
					WithArgs(cutoff, 1000).WillReturnResult(sqlmock.NewResult(0, 3))
				m.ExpectCommit()
			},
			want: 3,
		},
		{name: "上限0以下は上限なしの削除にせず弾く", limit: 0, mock: func(sqlmock.Sqlmock) {}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newCompanyEntryRepoTestDB(t)
			tc.mock(mock)
			n, err := NewContactInquiryRepository(db).DeleteExpired(context.Background(), cutoff, tc.limit)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if n != tc.want {
				t.Errorf("deleted = %d, want %d", n, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Error(err)
			}
		})
	}
}
