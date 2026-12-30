package company

import (
	"Backend/internal/controllers/httpapi"
	companyauth "Backend/internal/services/companyauth"
	"Backend/internal/services/shared"
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
)

type AdminCompanyUserController struct {
	svc *companyauth.CompanyUserService
}

func NewAdminCompanyUserController(svc *companyauth.CompanyUserService) *AdminCompanyUserController {
	return &AdminCompanyUserController{svc: svc}
}

func (c *AdminCompanyUserController) Invite(ctx echo.Context) error {
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	var req companyauth.InviteRequest
	if err := ctx.Bind(&req); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	user, err := c.svc.Invite(companyID, req)
	if err != nil {
		return mapCompanyAuthError(err)
	}
	return ctx.JSON(http.StatusCreated, map[string]any{
		"id":         user.ID,
		"company_id": user.CompanyID,
		"email":      user.Email,
		"name":       user.Name,
		"role":       user.Role,
	})
}

type setCompanyUserDisabledRequest struct {
	Disabled bool `json:"disabled"`
}

// SetDisabled は企業ユーザーの有効/無効を切り替える（#1196）。
// PATCH /api/admin/companies/:id/company-users/:userID
//
// 行を削除しないのは company_student_tags.created_by が参照しているため。
// 削除するとその担当者が付けた自社タグまで失われる。
func (c *AdminCompanyUserController) SetDisabled(ctx echo.Context) error {
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	companyUserID, err := httpapi.UintParam(ctx, "userID")
	if err != nil {
		return err
	}
	var req setCompanyUserDisabledRequest
	if err := ctx.Bind(&req); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	user, err := c.svc.SetDisabled(companyID, companyUserID, req.Disabled)
	if err != nil {
		return mapCompanyAuthError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"id":          user.ID,
		"company_id":  user.CompanyID,
		"email":       user.Email,
		"disabled":    user.Disabled(),
		"disabled_at": user.DisabledAt,
	})
}

func (c *AdminCompanyUserController) List(ctx echo.Context) error {
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	users, err := c.svc.ListByCompany(companyID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	items := make([]map[string]any, 0, len(users))
	for _, u := range users {
		items = append(items, map[string]any{
			"id":             u.ID,
			"company_id":     u.CompanyID,
			"email":          u.Email,
			"name":           u.Name,
			"role":           u.Role,
			"password_set":   u.PasswordSet(),
			"invite_pending": !u.PasswordSet(),
			"disabled":       u.Disabled(),
			"disabled_at":    u.DisabledAt,
		})
	}
	return ctx.JSON(http.StatusOK, map[string]any{"items": items})
}

type CompanyPortalController struct {
	svc *companyauth.CompanyUserService
}

func NewCompanyPortalController(svc *companyauth.CompanyUserService) *CompanyPortalController {
	return &CompanyPortalController{svc: svc}
}

// GetCompany は自社 company_id のみ閲覧可能（他社は 403）。
func (c *CompanyPortalController) GetCompany(ctx echo.Context) error {
	companyUserID, ok := httpapi.CompanyUserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	if err := c.svc.EnsureCompanyAccess(companyUserID, companyID); err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "Forbidden")
		}
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"company_id": companyID,
		"message":    "ok",
	})
}
