package company

// 本選考の選考ステップと面接の予定（SOCAIAGENT-911）。
//
// company_id は JWT 由来の値だけを使う。他社の応募と存在しないIDはどちらも 403。
// 遷移ルールと面接リンクの検証は Service（application.SelectionService）に集約している。

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/application"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
)

type portalSelection interface {
	MoveStage(ctx context.Context, companyID, applicationID uint, next string, discloseAt *time.Time) (*models.UserApplicationStatus, string, error)
	CreateInterview(ctx context.Context, companyID, applicationID uint, in application.InterviewInput) (*models.SelectionInterview, error)
	ForCompanyApplications(ctx context.Context, companyID uint, apps []*models.UserApplicationStatus) (map[uint]string, map[uint][]models.SelectionInterview, error)
}

// SetSelection は選考ステップと面接の予定を注入する。未設定なら一覧に段階を添えず、更新系は 503。
func (c *CompanyPortalApplicationController) SetSelection(s portalSelection) {
	c.selection = s
}

// selectionReady は owner 判定・企業IDと注入の確認をまとめる。
func (c *CompanyPortalApplicationController) selectionReady(ctx echo.Context, ownerOnlyMsg string) (uint, uint, error) {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return 0, 0, httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	if !middleware.CompanyUserIsOwner(ctx.Request().Context()) {
		return 0, 0, httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, ownerOnlyMsg)
	}
	if c.selection == nil {
		return 0, 0, httpapi.NewAPIError(http.StatusServiceUnavailable, httpapi.ErrCodeServiceUnavail, "選考ステップは現在利用できません")
	}
	id, apiErr := httpapi.UintParam(ctx, "id")
	if apiErr != nil {
		return 0, 0, apiErr
	}
	return companyID, id, nil
}

type updateStageBody struct {
	SelectionStage string `json:"selection_stage"`
	// ResultDiscloseAt は不合格の結果を学生に見せ始める日時。不合格のときだけ使う。省略すると即時。
	ResultDiscloseAt *time.Time `json:"result_disclose_at"`
}

// UpdateStage PATCH /api/company-portal/applications/:id/stage
//
// 選考ステップを1つ進める、または不合格にする。選考ステータスと同じく owner のみ。
// 不合格にすると選考ステータスも不採用になる（学生には result_disclose_at まで前の状態が見える）。
func (c *CompanyPortalApplicationController) UpdateStage(ctx echo.Context) error {
	companyID, id, err := c.selectionReady(ctx, "選考ステップの変更は管理者のみ行えます")
	if err != nil {
		return err
	}
	var body updateStageBody
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	stage := strings.TrimSpace(body.SelectionStage)
	if stage == "" {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "selection_stage は必須です")
	}
	app, next, err := c.selection.MoveStage(ctx.Request().Context(), companyID, id, stage, body.ResultDiscloseAt)
	if err != nil {
		return mapSelectionError(err)
	}
	item := toApplicationItem(app, "")
	item.SelectionStage = next
	return ctx.JSON(http.StatusOK, item)
}

type createInterviewBody struct {
	Stage           string    `json:"stage"`
	ScheduledAt     time.Time `json:"scheduled_at"`
	MeetingProvider string    `json:"meeting_provider"`
	MeetingURL      string    `json:"meeting_url"`
}

// CreateInterview POST /api/company-portal/applications/:id/interviews
//
// 面接の予定と Zoom/Meet の面接リンクを設定する。owner のみ。
// 面接官の登録（確認済みの面接官だけ）と録画同意は後続の PR で足す。
func (c *CompanyPortalApplicationController) CreateInterview(ctx echo.Context) error {
	companyID, id, err := c.selectionReady(ctx, "面接の設定は管理者のみ行えます")
	if err != nil {
		return err
	}
	var body createInterviewBody
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	iv, err := c.selection.CreateInterview(ctx.Request().Context(), companyID, id, application.InterviewInput{
		Stage:           strings.TrimSpace(body.Stage),
		ScheduledAt:     body.ScheduledAt,
		MeetingProvider: strings.TrimSpace(body.MeetingProvider),
		MeetingURL:      strings.TrimSpace(body.MeetingURL),
	})
	if err != nil {
		return mapSelectionError(err)
	}
	return ctx.JSON(http.StatusCreated, iv)
}

// mapSelectionError はサービス層のエラーを HTTP へ写す。本文には先頭のコードを除いた文言を出す。
func mapSelectionError(err error) error {
	switch {
	case errors.Is(err, shared.ErrForbidden):
		return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "この応募を操作する権限がありません")
	case errors.Is(err, application.ErrSelectionInvalid):
		return httpapi.NewAPIError(http.StatusUnprocessableEntity, httpapi.ErrCodeValidationError,
			strings.TrimPrefix(err.Error(), application.ErrSelectionInvalid.Error()+": "))
	case errors.Is(err, application.ErrSelectionConflict):
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeConflict,
			strings.TrimPrefix(err.Error(), application.ErrSelectionConflict.Error()+": "))
	}
	return httpapi.InternalError(err)
}
