package company

// 本選考の選考ステップと面接の予定のテスト（SOCAIAGENT-911）。
// 遷移ルール・URL 検証そのものは services/application/selection_stage_test.go で見る。
// ここでは owner 限定・JWT 由来の企業・エラーの HTTP への写しを見る。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/services/application"
	"Backend/internal/services/shared"
)

type fakePortalSelection struct {
	err error

	movedCompanyID, movedAppID uint
	movedStage                 string
	movedDiscloseAt            *time.Time
	created                    *application.InterviewInput
	createdCompanyID           uint

	stages     map[uint]string
	interviews map[uint][]models.SelectionInterview
}

func (f *fakePortalSelection) MoveStage(_ context.Context, companyID, applicationID uint, next string, discloseAt *time.Time) (*models.UserApplicationStatus, string, error) {
	f.movedCompanyID, f.movedAppID, f.movedStage, f.movedDiscloseAt = companyID, applicationID, next, discloseAt
	if f.err != nil {
		return nil, "", f.err
	}
	return &models.UserApplicationStatus{ID: applicationID, CompanyID: companyID, Status: "applied"}, next, nil
}

func (f *fakePortalSelection) CreateInterview(_ context.Context, companyID, applicationID uint, in application.InterviewInput) (*models.SelectionInterview, error) {
	f.createdCompanyID = companyID
	f.created = &in
	if f.err != nil {
		return nil, f.err
	}
	return &models.SelectionInterview{ID: 1, ApplicationID: applicationID, Stage: in.Stage, MeetingURL: in.MeetingURL}, nil
}

func (f *fakePortalSelection) ForCompanyApplications(context.Context, uint, []*models.UserApplicationStatus) (map[uint]string, map[uint][]models.SelectionInterview, error) {
	return f.stages, f.interviews, f.err
}

func newSelectionCtrl(sel *fakePortalSelection) *CompanyPortalApplicationController {
	ctrl := NewCompanyPortalApplicationController(&fakePortalApps{}, &fakePortalJobs{}, &fakePortalStudents{})
	ctrl.SetSelection(sel)
	return ctrl
}

func TestCompanyPortalSelection_UpdateStage(t *testing.T) {
	tests := []struct {
		name       string
		role       string
		body       string
		svcErr     error
		wantStatus int
		wantCalled bool
	}{
		{"owner は進められる", models.CompanyUserRoleOwner, `{"selection_stage":"second"}`, nil, http.StatusOK, true},
		{"公開日時の誤りは422", models.CompanyUserRoleOwner, `{"selection_stage":"rejected","result_disclose_at":"2020-01-01T00:00:00Z"}`, fmt.Errorf("%w: x", application.ErrSelectionInvalid), http.StatusUnprocessableEntity, true},
		{"member は403", "member", `{"selection_stage":"second"}`, nil, http.StatusForbidden, false},
		{"他社の応募は403", models.CompanyUserRoleOwner, `{"selection_stage":"second"}`, shared.ErrForbidden, http.StatusForbidden, true},
		{"不正な遷移は409", models.CompanyUserRoleOwner, `{"selection_stage":"final"}`, fmt.Errorf("%w: x", application.ErrSelectionConflict), http.StatusConflict, true},
		{"未知の段階は422", models.CompanyUserRoleOwner, `{"selection_stage":"x"}`, fmt.Errorf("%w: x", application.ErrSelectionInvalid), http.StatusUnprocessableEntity, true},
		{"空の段階は400", models.CompanyUserRoleOwner, `{"selection_stage":" "}`, nil, http.StatusBadRequest, false},
		{"壊れた本文は400", models.CompanyUserRoleOwner, `{`, nil, http.StatusBadRequest, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sel := &fakePortalSelection{err: tt.svcErr}
			ctrl := newSelectionCtrl(sel)
			c, rec := portalRequest(t, http.MethodPatch, "/applications/7/stage", tt.body, 5, tt.role)
			c.SetParamNames("id")
			c.SetParamValues("7")

			err := ctrl.UpdateStage(c)
			if tt.wantStatus == http.StatusOK {
				if err != nil || rec.Code != http.StatusOK {
					t.Fatalf("err=%v status=%d", err, rec.Code)
				}
				var got applicationItem
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if got.SelectionStage != "second" {
					t.Errorf("selection_stage = %q", got.SelectionStage)
				}
			} else {
				assertAPIStatus(t, err, tt.wantStatus)
			}
			if (sel.movedAppID != 0) != tt.wantCalled {
				t.Fatalf("サービス呼び出し = %v, want %v", sel.movedAppID != 0, tt.wantCalled)
			}
			if tt.wantCalled && sel.movedCompanyID != 5 {
				t.Errorf("company_id が JWT 由来でない: %d", sel.movedCompanyID)
			}
		})
	}
}

func TestCompanyPortalSelection_CreateInterview(t *testing.T) {
	const okBody = `{"stage":"first","scheduled_at":"2027-01-20T10:00:00+09:00","meeting_provider":"zoom","meeting_url":" https://zoom.us/j/1 ","company_id":999}`
	tests := []struct {
		name       string
		role       string
		body       string
		svcErr     error
		wantStatus int
		wantCalled bool
	}{
		{"owner は設定できる", models.CompanyUserRoleOwner, okBody, nil, http.StatusCreated, true},
		{"member は403", "member", okBody, nil, http.StatusForbidden, false},
		{"他社の応募は403", models.CompanyUserRoleOwner, okBody, shared.ErrForbidden, http.StatusForbidden, true},
		{"URL不正は422", models.CompanyUserRoleOwner, okBody, fmt.Errorf("%w: x", application.ErrSelectionInvalid), http.StatusUnprocessableEntity, true},
		{"終わった選考は409", models.CompanyUserRoleOwner, okBody, fmt.Errorf("%w: x", application.ErrSelectionConflict), http.StatusConflict, true},
		{"日時の形式が違えば400", models.CompanyUserRoleOwner, `{"stage":"first","scheduled_at":"明日"}`, nil, http.StatusBadRequest, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sel := &fakePortalSelection{err: tt.svcErr}
			ctrl := newSelectionCtrl(sel)
			c, rec := portalRequest(t, http.MethodPost, "/applications/7/interviews", tt.body, 5, tt.role)
			c.SetParamNames("id")
			c.SetParamValues("7")

			err := ctrl.CreateInterview(c)
			if tt.wantStatus == http.StatusCreated {
				if err != nil || rec.Code != http.StatusCreated {
					t.Fatalf("err=%v status=%d", err, rec.Code)
				}
			} else {
				assertAPIStatus(t, err, tt.wantStatus)
			}
			if (sel.created != nil) != tt.wantCalled {
				t.Fatalf("サービス呼び出し = %v, want %v", sel.created != nil, tt.wantCalled)
			}
			if !tt.wantCalled {
				return
			}
			if sel.createdCompanyID != 5 {
				t.Errorf("company_id が JWT 由来でない: %d", sel.createdCompanyID)
			}
			want := time.Date(2027, 1, 20, 1, 0, 0, 0, time.UTC)
			if sel.created.MeetingURL != "https://zoom.us/j/1" || !sel.created.ScheduledAt.Equal(want) {
				t.Errorf("入力が渡っていない: %+v", sel.created)
			}
		})
	}
}

func TestCompanyPortalSelection_List_段階と面接を添える(t *testing.T) {
	apps := &fakePortalApps{apps: []*models.UserApplicationStatus{{ID: 7, UserID: 2, CompanyID: 5}}, total: 1}
	ctrl := NewCompanyPortalApplicationController(apps, &fakePortalJobs{}, &fakePortalStudents{})
	ctrl.SetSelection(&fakePortalSelection{
		stages:     map[uint]string{7: "first"},
		interviews: map[uint][]models.SelectionInterview{7: {{ID: 3, ApplicationID: 7, Stage: "first"}}},
	})
	c, rec := portalRequest(t, http.MethodGet, "/applications", "", 5, "member")
	if err := ctrl.List(c); err != nil {
		t.Fatal(err)
	}
	var got applicationListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Applications) != 1 || got.Applications[0].SelectionStage != "first" || len(got.Applications[0].Interviews) != 1 {
		t.Errorf("got = %+v", got.Applications)
	}
}

func TestCompanyPortalSelection_未設定なら503(t *testing.T) {
	ctrl := NewCompanyPortalApplicationController(&fakePortalApps{}, &fakePortalJobs{}, &fakePortalStudents{})
	c, _ := portalRequest(t, http.MethodPatch, "/applications/7/stage", `{"selection_stage":"first"}`, 5, models.CompanyUserRoleOwner)
	c.SetParamNames("id")
	c.SetParamValues("7")
	assertAPIStatus(t, ctrl.UpdateStage(c), http.StatusServiceUnavailable)
}

// 選考ステップが取れなくても応募一覧は返す（selection_stage を付けない）。
func TestCompanyPortalSelection_List_ステップ取得失敗でも一覧は返す(t *testing.T) {
	apps := &fakePortalApps{apps: []*models.UserApplicationStatus{{ID: 7, UserID: 2, CompanyID: 5}}, total: 1}
	ctrl := NewCompanyPortalApplicationController(apps, &fakePortalJobs{}, &fakePortalStudents{})
	ctrl.SetSelection(&fakePortalSelection{err: errors.New("db down")})
	c, rec := portalRequest(t, http.MethodGet, "/applications", "", 5, "member")
	if err := ctrl.List(c); err != nil {
		t.Fatal(err)
	}
	var got applicationListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Applications) != 1 || got.Applications[0].SelectionStage != "" {
		t.Errorf("got = %+v", got.Applications)
	}
}

// 不合格の公開日時をサービスへ渡す（SOCAIAGENT-911）。
func TestCompanyPortalSelection_UpdateStage_公開日時を渡す(t *testing.T) {
	sel := &fakePortalSelection{}
	ctrl := newSelectionCtrl(sel)
	c, rec := portalRequest(t, http.MethodPatch, "/applications/7/stage", `{"selection_stage":"rejected","result_disclose_at":"2027-01-12T10:00:00+09:00"}`, 5, models.CompanyUserRoleOwner)
	c.SetParamNames("id")
	c.SetParamValues("7")
	if err := ctrl.UpdateStage(c); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("err=%v status=%d", err, rec.Code)
	}
	want := time.Date(2027, 1, 12, 1, 0, 0, 0, time.UTC)
	if sel.movedDiscloseAt == nil || !sel.movedDiscloseAt.Equal(want) {
		t.Errorf("公開日時 = %v, want %v", sel.movedDiscloseAt, want)
	}
}
