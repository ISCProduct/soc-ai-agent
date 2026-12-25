package admin_test

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/auth"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// countingWithdrawalRepo は退会の書き込み回数だけを数える。
type countingWithdrawalRepo struct {
	repository.UserWithdrawalRepository
	withdrawn int
}

func (r *countingWithdrawalRepo) Withdraw(uint, time.Time, repository.WithdrawalRecordBuilder) error {
	r.withdrawn++
	return nil
}

// TestDelete_ByTargetRole は退会操作の権限確認が職員ロール変更の方針とそろうことを検証する(SOCAIAGENT-1081)。
// 管理者・職員の退会は無制限管理者のみ、学生は担当校の管理者も可。
func TestDelete_ByTargetRole(t *testing.T) {
	schoolID := uint(5)
	tests := []struct {
		name       string
		restricted bool
		target     models.User
		wantStatus int
	}{
		{"担当校の管理者は職員を退会させられない", true, models.User{ID: 2, SchoolID: &schoolID, Role: models.UserRoleStaff}, http.StatusForbidden},
		{"担当校の管理者は管理者を退会させられない", true, models.User{ID: 2, SchoolID: &schoolID, IsAdmin: true}, http.StatusForbidden},
		{"担当校の管理者は自校の学生を退会させられる", true, models.User{ID: 2, SchoolID: &schoolID, Role: models.UserRoleStudent}, http.StatusOK},
		{"無制限管理者は職員を退会させられる", false, models.User{ID: 2, SchoolID: &schoolID, Role: models.UserRoleStaff}, http.StatusOK},
		{"無制限管理者は管理者を退会させられる", false, models.User{ID: 2, SchoolID: &schoolID, IsAdmin: true}, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := tt.target
			userRepo := &mocks.UserRepositoryMock{}
			userRepo.On("GetUserByID", uint(2)).Return(&target, nil)
			schoolRepo := &mocks.SchoolRepositoryMock{}
			if tt.restricted {
				schoolRepo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{{ID: schoolID, Name: "担当校"}}, nil)
				schoolRepo.On("FindByID", schoolID).Return(&models.School{ID: schoolID, Name: "担当校"}, nil)
			} else {
				schoolRepo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{}, nil)
			}
			withdrawals := &countingWithdrawalRepo{}
			ctrl := newAdminUserController(userRepo, schoolRepo)
			ctrl.SetDeletionService(auth.NewUserDeletionService(withdrawals, nil, nil))

			req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodDelete, "/api/admin/users/2", nil), 1)
			ctx := testsupport.NewCtx(req, httptest.NewRecorder())
			ctx.SetParamNames("id")
			ctx.SetParamValues("2")
			testsupport.AssertStatus(t, ctrl.Delete, ctx, tt.wantStatus)
			if tt.wantStatus == http.StatusForbidden {
				var he *echo.HTTPError
				if err := ctrl.Delete(ctx); !errors.As(err, &he) || he.Message != "管理者・職員アカウントの退会は無制限管理者のみ可能です" {
					t.Fatalf("err = %v, want 403 message for admin/staff", err)
				}
			}

			wantWithdrawn := 0
			if tt.wantStatus == http.StatusOK {
				wantWithdrawn = 1
			}
			if withdrawals.withdrawn != wantWithdrawn {
				t.Fatalf("withdraw calls = %d, want %d", withdrawals.withdrawn, wantWithdrawn)
			}
		})
	}
}
