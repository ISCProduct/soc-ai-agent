package admin_test

// 管理画面 CSV 出力の数式埋め込み対策と、集計エラー・件数上限の扱いを固定するテスト。
//
// 実行: cd Backend && go test ./internal/controllers/admin/... -run "ExportCSV_" -v

import (
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"encoding/csv"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func exportCSVReq() *http.Request {
	return testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), nil)
}

func TestAdminDashboardController_ExportCSV_SanitizesFormulaCells(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"イコール", "=1+1", "'=1+1"},
		{"プラス", "+1", "'+1"},
		{"マイナス", "-1", "'-1"},
		{"アットマーク", "@x", "'@x"},
		{"タブ", "\t1", "'\t1"},
		{"復帰", "\r1", "'\r1"},
		{"通常の氏名", "田中 太郎", "田中 太郎"},
		{"カンマ入り", "田中,太郎", "田中,太郎"},
		{"改行入り", "田中\n太郎", "田中\n太郎"},
		{"引用符入り", `田中"太郎`, `田中"太郎`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userRepo := &mocks.UserRepositoryMock{}
			sessRepo := &mocks.DashboardSessionRepoMock{}
			repRepo := &mocks.DashboardReportRepoMock{}
			userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).
				Return([]models.User{{ID: 1, Name: tt.in, Email: tt.in, TargetLevel: tt.in}}, int64(1), nil)
			sessRepo.On("GetUserStatsBatch", []uint{1}).Return(map[uint]repositories.UserSessionStat{}, nil)
			sessRepo.On("ListFinishedSessionIDsByUsers", []uint{1}).Return(map[uint][]uint{}, nil)
			repRepo.On("FindBySessionIDs", []uint(nil)).Return([]models.InterviewReport{}, nil)

			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, repRepo).ExportCSV, testsupport.NewCtx(exportCSVReq(), rec), http.StatusOK)

			body := strings.TrimPrefix(rec.Body.String(), "\xef\xbb\xbf")
			records, err := csv.NewReader(strings.NewReader(body)).ReadAll()
			if assert.NoError(t, err) && assert.Len(t, records, 2) {
				assert.Equal(t, []string{"ユーザーID", "名前", "メール", "ロール", "登録日", "練習回数", "最終練習日", "平均スコア"}, records[0])
				assert.Equal(t, "1", records[1][0])
				// 名前・メール・ロール
				assert.Equal(t, []string{tt.want, tt.want, tt.want}, records[1][1:4])
			}
		})
	}
}

func TestAdminDashboardController_ExportCSV_StatsError_Returns500(t *testing.T) {
	userRepo := &mocks.UserRepositoryMock{}
	sessRepo := &mocks.DashboardSessionRepoMock{}
	userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).Return([]models.User{{ID: 1, Name: "u1"}}, int64(1), nil)
	sessRepo.On("GetUserStatsBatch", []uint{1}).Return(nil, errors.New("db error"))

	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, nil).ExportCSV, testsupport.NewCtx(exportCSVReq(), rec), http.StatusInternalServerError)
	assert.NotContains(t, rec.Body.String(), "ユーザーID")
}

func TestAdminDashboardController_ExportCSV_TooManyUsers_Returns413(t *testing.T) {
	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).Return([]models.User{{ID: 1, Name: "u1"}}, int64(10001), nil)

	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, nil, nil).ExportCSV, testsupport.NewCtx(exportCSVReq(), rec), http.StatusRequestEntityTooLarge)
}
