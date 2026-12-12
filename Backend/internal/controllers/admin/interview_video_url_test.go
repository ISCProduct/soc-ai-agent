package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/school"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/mock"
)

// fakeVideoURLSigner は呼ばれた発行方法を記録する（S3 には行かない）。
type fakeVideoURLSigner struct {
	getCalls, downloadCalls int
	downloadFileName        string
}

func (f *fakeVideoURLSigner) PresignGetURL(_ context.Context, key string, _ time.Duration) (string, error) {
	f.getCalls++
	return "https://s3.example/" + key + "?inline", nil
}

func (f *fakeVideoURLSigner) PresignDownloadURL(_ context.Context, key, fileName string, _ time.Duration) (string, error) {
	f.downloadCalls++
	f.downloadFileName = fileName
	return "https://s3.example/" + key + "?attachment", nil
}

// 録画の署名付き URL は、動画の持ち主の学校で認可してから発行する（SOCAIAGENT-916）。
// DL 用（download=1）も同じ認可を通り、S3 未設定なら保存済みの生 URL を返さない。
func TestAdminInterviewController_VideoURL_Authz(t *testing.T) {
	const (
		ownSchool   = uint(1)
		otherSchool = uint(99)
	)
	asStaff := func(r *http.Request) *http.Request { return testsupport.WithStaffUserID(r, 42) }
	asAdmin := func(r *http.Request) *http.Request { return testsupport.WithAdminUserID(r, 42) }

	tests := []struct {
		name         string
		as           func(*http.Request) *http.Request
		assigned     []models.School // 呼び出し元の担当校
		ownerSchool  uint            // 動画の持ち主の学校
		download     bool
		noS3         bool
		wantStatus   int
		wantGet      int
		wantDownload int
	}{
		{name: "他校の職員は403", as: asStaff, assigned: []models.School{{ID: ownSchool}}, ownerSchool: otherSchool, wantStatus: http.StatusForbidden},
		{name: "担当校の職員は200", as: asStaff, assigned: []models.School{{ID: ownSchool}}, ownerSchool: ownSchool, wantStatus: http.StatusOK, wantGet: 1},
		{name: "担当校なしの職員は403", as: asStaff, assigned: nil, ownerSchool: ownSchool, wantStatus: http.StatusForbidden},
		{name: "担当校制限なしの管理者は200", as: asAdmin, assigned: nil, ownerSchool: otherSchool, wantStatus: http.StatusOK, wantGet: 1},
		{name: "DLでも他校は403", as: asStaff, assigned: []models.School{{ID: ownSchool}}, ownerSchool: otherSchool, download: true, wantStatus: http.StatusForbidden},
		{name: "DLで担当校は200で保存用URLを発行", as: asStaff, assigned: []models.School{{ID: ownSchool}}, ownerSchool: ownSchool, download: true, wantStatus: http.StatusOK, wantDownload: 1},
		{name: "S3未設定のDLは503", as: asStaff, assigned: []models.School{{ID: ownSchool}}, ownerSchool: ownSchool, download: true, noS3: true, wantStatus: http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ownerSchoolID := tt.ownerSchool
			videoRepo := &mocks.InterviewVideoRepositoryMock{}
			videoRepo.On("FindByID", mock.Anything, uint(7)).Return(&models.InterviewVideo{
				ID: 7, UserID: 3, Status: "done", DriveFileID: "interview-videos/3/a.webm",
				DriveFileURL: "https://bucket.example/raw.webm", FileName: "a.webm",
			}, nil)
			userRepo := &mocks.UserRepositoryMock{}
			userRepo.On("GetUserByID", uint(3)).Return(&models.User{Email: "u3@example.com", SchoolID: &ownerSchoolID}, nil)
			schoolRepo := &mocks.SchoolRepositoryMock{}
			schoolRepo.On("ListSchoolsForAdmin", uint(42)).Return(tt.assigned, nil)
			// 学園一致の検査（#1675）を通す。拒否の理由は担当校かどうかだけにする。
			schoolRepo.On("FindByID", ownerSchoolID).Return(&models.School{ID: ownerSchoolID}, nil).Maybe()

			c := admincontrollers.NewAdminInterviewController(nil, videoRepo, nil)
			c.SetSchoolAccess(userRepo, nil, school.NewSchoolService(schoolRepo, nil))
			signer := &fakeVideoURLSigner{}
			if !tt.noS3 {
				c.SetVideoURLSigner(signer)
			}

			target := "/api/admin/interviews/videos/7/url"
			if tt.download {
				target += "?download=1"
			}
			rec := httptest.NewRecorder()
			ctx := testsupport.NewCtx(tt.as(httptest.NewRequest(http.MethodGet, target, nil)), rec)
			ctx.SetParamNames("video_id")
			ctx.SetParamValues("7")

			status := http.StatusOK
			if err := c.VideoURL(ctx); err != nil {
				he, ok := err.(*echo.HTTPError)
				if !ok {
					t.Fatalf("想定外のエラー: %v", err)
				}
				status = he.Code
			}
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
			if signer.getCalls != tt.wantGet || signer.downloadCalls != tt.wantDownload {
				t.Errorf("発行回数 get=%d download=%d, want get=%d download=%d",
					signer.getCalls, signer.downloadCalls, tt.wantGet, tt.wantDownload)
			}
			if tt.wantStatus != http.StatusOK {
				return
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["url"] == "" {
				t.Fatalf("url が返っていない: %s", rec.Body.String())
			}
			if tt.wantDownload == 1 && signer.downloadFileName != "a.webm" {
				t.Errorf("保存名 = %q, want a.webm", signer.downloadFileName)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store（署名付き URL を共有キャッシュに残さない）", got)
			}
		})
	}
}

// S3 未設定のローカルでは、再生だけ保存済み URL で続けられる。
func TestAdminInterviewController_VideoURL_NoS3PlaybackFallsBackToStoredURL(t *testing.T) {
	videoRepo := &mocks.InterviewVideoRepositoryMock{}
	videoRepo.On("FindByID", mock.Anything, uint(7)).Return(&models.InterviewVideo{
		ID: 7, UserID: 3, Status: "done", DriveFileID: "k", DriveFileURL: "http://localhost/raw.webm",
	}, nil)
	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("GetUserByID", uint(3)).Return(&models.User{Email: "u3@example.com"}, nil)
	schoolRepo := &mocks.SchoolRepositoryMock{}
	schoolRepo.On("ListSchoolsForAdmin", uint(42)).Return([]models.School{}, nil)
	c := admincontrollers.NewAdminInterviewController(nil, videoRepo, nil)
	c.SetSchoolAccess(userRepo, nil, school.NewSchoolService(schoolRepo, nil))

	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/interviews/videos/7/url", nil), 42), rec)
	ctx.SetParamNames("video_id")
	ctx.SetParamValues("7")
	if err := c.VideoURL(ctx); err != nil {
		t.Fatalf("VideoURL: %v", err)
	}
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["url"] != "http://localhost/raw.webm" {
		t.Errorf("url = %q", body["url"])
	}
}
