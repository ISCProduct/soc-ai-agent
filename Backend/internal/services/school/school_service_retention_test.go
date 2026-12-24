package school_test

import (
	"errors"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/services/school"

	"github.com/stretchr/testify/mock"
)

func intp(v int) *int { return &v }

// 保存期間の変更は学園の行のロックの中で学校を読み直して保存する。
// 契約・ドメインの保存と同時に走っても、先に読んだ古い行で契約の列を消さない（SOCAIAGENT-989）。
func TestSchoolService_UpdateInterviewVideoRetention_SavesFreshRowUnderLock(t *testing.T) {
	pro := "pro"
	repo := &mocks.SchoolRepositoryMock{}
	// 1回目（ロックの外）は古い行、2回目（ロックの中）は契約が保存された後の最新の行
	repo.On("FindByID", uint(3)).Return(&models.School{ID: 3, OrganizationID: 7}, nil).Once()
	repo.On("FindByID", uint(3)).Return(&models.School{ID: 3, OrganizationID: 7, Plan: &pro, EmailDomains: "a1.example.ac.jp"}, nil).Once()
	repo.On("WithOrganizationLock", uint(7)).Return(nil)
	var saved *models.School
	repo.On("Update", mock.Anything).Run(func(args mock.Arguments) { saved = args.Get(0).(*models.School) }).Return(nil)

	got, err := school.NewSchoolService(repo, nil).UpdateInterviewVideoRetention(3, intp(30))
	if err != nil {
		t.Fatal(err)
	}
	repo.AssertCalled(t, "WithOrganizationLock", uint(7))
	if saved == nil || saved.Plan == nil || *saved.Plan != "pro" || saved.EmailDomains != "a1.example.ac.jp" {
		t.Fatalf("最新の契約・ドメインを保ったまま保存していない: %+v", saved)
	}
	if saved.InterviewVideoRetentionDays == nil || *saved.InterviewVideoRetentionDays != 30 || got != saved {
		t.Fatalf("保存期間が入っていない: %+v", saved)
	}
}

func TestSchoolService_UpdateInterviewVideoRetention_Errors(t *testing.T) {
	if _, err := school.NewSchoolService(&mocks.SchoolRepositoryMock{}, nil).UpdateInterviewVideoRetention(3, intp(45)); !errors.Is(err, school.ErrInvalidVideoRetention) {
		t.Fatalf("不正な日数: err = %v", err)
	}
	repo := &mocks.SchoolRepositoryMock{}
	repo.On("FindByID", uint(3)).Return(&models.School{ID: 3, OrganizationID: 7}, nil).Once()
	repo.On("FindByID", uint(3)).Return(nil, nil).Once()
	repo.On("WithOrganizationLock", uint(7)).Return(nil)
	if _, err := school.NewSchoolService(repo, nil).UpdateInterviewVideoRetention(3, intp(30)); !errors.Is(err, school.ErrSchoolNotFound) {
		t.Fatalf("ロックの間に消えた学校: err = %v", err)
	}
}
