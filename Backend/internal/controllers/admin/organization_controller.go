package admin

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/models"
	"Backend/internal/services/organization"
	"errors"
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
)

// AdminOrganizationController はプラットフォーム管理者向け組織 CRUD。
type AdminOrganizationController struct {
	orgs *organization.OrganizationService
	// consentURL は Entra のテナント ID から「組織全体の同意」の URL を作る（SOCAIAGENT-985）。
	// nil（Microsoft の設定が無い環境）なら URL を付けない。
	consentURL func(tenantID string) string
}

// SetMicrosoftAdminConsentURL は学校の管理者に渡す同意の URL の作り方を注入する。
func (c *AdminOrganizationController) SetMicrosoftAdminConsentURL(f func(tenantID string) string) {
	c.consentURL = f
}

// withConsentURL は方式が Microsoft でテナント ID がある学園に、管理者の同意の URL を付ける。
func (c *AdminOrganizationController) withConsentURL(org *models.Organization) {
	if c.consentURL == nil || org.LoginMethod != models.OrgLoginMicrosoft || org.EntraTenantID == nil {
		return
	}
	org.MicrosoftAdminConsentURL = c.consentURL(*org.EntraTenantID)
}

func NewAdminOrganizationController(orgs *organization.OrganizationService) *AdminOrganizationController {
	return &AdminOrganizationController{orgs: orgs}
}

type createOrganizationRequest struct {
	Name              string `json:"name"`
	Slug              string `json:"slug"`
	Plan              string `json:"plan"`
	ContractStartDate string `json:"contract_start_date"`
	ContractEndDate   string `json:"contract_end_date"`
}

type updateOrganizationRequest struct {
	Name              *string `json:"name"`
	Status            *string `json:"status"`
	Plan              *string `json:"plan"`
	ContractStartDate *string `json:"contract_start_date"`
	ContractEndDate   *string `json:"contract_end_date"`
	// ログインの設定（SOCAIAGENT-985）
	LoginMethod   *string   `json:"login_method"`
	EmailDomains  *[]string `json:"email_domains"`
	EntraTenantID *string   `json:"entra_tenant_id"`
}

type addMemberRequest struct {
	UserID uint   `json:"user_id"`
	Role   string `json:"role"`
}

type updateMemberRequest struct {
	Role string `json:"role"`
}

// List GET /api/admin/organizations
func (c *AdminOrganizationController) List(ctx echo.Context) error {
	// limit は 100 で頭打ち（未指定・0・数値以外は既定値）。100 を超えたら既定値に戻していたのを他の一覧と揃えた（SOCAIAGENT-973）
	limit := httpapi.LimitQuery(ctx, "limit", 25)
	offset := 0
	if o, err := strconv.Atoi(ctx.QueryParam("offset")); err == nil && o >= 0 {
		offset = o
	}
	orgs, total, err := c.orgs.List(limit, offset)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"organizations": orgs,
		"total":         total,
		"limit":         limit,
		"offset":        offset,
	})
}

// Create POST /api/admin/organizations
func (c *AdminOrganizationController) Create(ctx echo.Context) error {
	var req createOrganizationRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	org, err := c.orgs.Create(organization.CreateOrganizationInput{
		Name:              req.Name,
		Slug:              req.Slug,
		Plan:              req.Plan,
		ContractStartDate: req.ContractStartDate,
		ContractEndDate:   req.ContractEndDate,
	})
	if err != nil {
		return mapOrgError(err)
	}
	return ctx.JSON(http.StatusCreated, org)
}

// Get GET /api/admin/organizations/:id
func (c *AdminOrganizationController) Get(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	org, err := c.orgs.Get(id)
	if err != nil {
		return mapOrgError(err)
	}
	c.withConsentURL(org)
	return ctx.JSON(http.StatusOK, org)
}

// Update PUT /api/admin/organizations/:id
func (c *AdminOrganizationController) Update(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	var req updateOrganizationRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	org, err := c.orgs.Update(ctx.Request().Context(), id, organization.UpdateOrganizationInput{
		Name:              req.Name,
		Status:            req.Status,
		Plan:              req.Plan,
		ContractStartDate: req.ContractStartDate,
		ContractEndDate:   req.ContractEndDate,
		LoginMethod:       req.LoginMethod,
		EmailDomains:      req.EmailDomains,
		EntraTenantID:     req.EntraTenantID,
	})
	if err != nil {
		return mapOrgError(err)
	}
	c.withConsentURL(org)
	return ctx.JSON(http.StatusOK, org)
}

// ListMembers GET /api/admin/organizations/:id/members
func (c *AdminOrganizationController) ListMembers(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	members, err := c.orgs.ListMembers(id)
	if err != nil {
		return mapOrgError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"members": members})
}

// AddMember POST /api/admin/organizations/:id/members
func (c *AdminOrganizationController) AddMember(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	var req addMemberRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	if req.UserID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "user_id is required")
	}
	member, err := c.orgs.AddMember(organization.AddMemberInput{
		OrganizationID: id,
		UserID:         req.UserID,
		Role:           req.Role,
	})
	if err != nil {
		return mapOrgError(err)
	}
	return ctx.JSON(http.StatusCreated, member)
}

// UpdateMember PUT /api/admin/organizations/:id/members/:user_id
func (c *AdminOrganizationController) UpdateMember(ctx echo.Context) error {
	orgID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	userID, err := httpapi.UintParam(ctx, "user_id")
	if err != nil {
		return err
	}
	var req updateMemberRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	member, err := c.orgs.UpdateMemberRole(orgID, userID, req.Role)
	if err != nil {
		return mapOrgError(err)
	}
	return ctx.JSON(http.StatusOK, member)
}

// RemoveMember DELETE /api/admin/organizations/:id/members/:user_id
func (c *AdminOrganizationController) RemoveMember(ctx echo.Context) error {
	orgID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	userID, err := httpapi.UintParam(ctx, "user_id")
	if err != nil {
		return err
	}
	if err := c.orgs.RemoveMember(orgID, userID); err != nil {
		return mapOrgError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]string{"message": "member removed"})
}

func mapOrgError(err error) error {
	switch {
	case errors.Is(err, organization.ErrOrganizationNotFound), errors.Is(err, organization.ErrMembershipNotFound):
		return echo.NewHTTPError(http.StatusNotFound, err.Error())
	case errors.Is(err, organization.ErrOrgSlugTaken), errors.Is(err, organization.ErrUserAlreadyInOrg),
		errors.Is(err, organization.ErrEmailDomainTaken), errors.Is(err, organization.ErrEntraTenantTaken):
		return echo.NewHTTPError(http.StatusConflict, err.Error())
	case errors.Is(err, organization.ErrInvalidOrgSlug),
		errors.Is(err, organization.ErrInvalidOrgRole),
		errors.Is(err, organization.ErrNameRequired),
		errors.Is(err, organization.ErrInvalidOrgStatus),
		errors.Is(err, organization.ErrInvalidOrgPlan),
		errors.Is(err, organization.ErrInvalidContractDate),
		errors.Is(err, organization.ErrContractDateRange),
		errors.Is(err, organization.ErrInvalidLoginMethod),
		errors.Is(err, organization.ErrInvalidEmailDomain),
		errors.Is(err, organization.ErrEmailDomainsTooLong),
		errors.Is(err, organization.ErrInvalidEntraTenantID),
		errors.Is(err, organization.ErrMicrosoftLoginIncomplete):
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	case errors.Is(err, organization.ErrCrossOrganization), errors.Is(err, organization.ErrOrganizationDisabled):
		return echo.NewHTTPError(http.StatusForbidden, err.Error())
	default:
		return httpapi.InternalError(err)
	}
}
