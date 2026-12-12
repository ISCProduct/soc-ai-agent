package repositories

import (
	"context"
	"testing"

	"Backend/internal/models"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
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
