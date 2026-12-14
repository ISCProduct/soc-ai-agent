package admin

// 学校向け外部 API の認証情報の管理（SOCAIAGENT-857）。
//
// 担当校の認証情報だけを一覧・発行・停止できる（school.SchoolService.ResolveAccess /
// CanAdminAccessSchool）。担当校0件の職員は一覧が空で、発行は 403。
// 担当外の認証情報の停止は 404（存在を明かさない）。
// 秘密の値は発行の応答で一度だけ返し、監査ログ・ログには出さない。

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/integration"
	"Backend/internal/services/school"

	"github.com/labstack/echo/v4"
)

type integrationAuditRecorder interface {
	Record(actorEmail, action, targetType string, targetID uint, metadata map[string]any)
}

// AdminIntegrationClientController は外部連携の認証情報を扱う。
type AdminIntegrationClientController struct {
	svc     *integration.Service
	schools *school.SchoolService
	audit   integrationAuditRecorder
}

func NewAdminIntegrationClientController(svc *integration.Service, schools *school.SchoolService, audit integrationAuditRecorder) *AdminIntegrationClientController {
	return &AdminIntegrationClientController{svc: svc, schools: schools, audit: audit}
}

// integrationClientView は一覧・発行の応答。秘密のハッシュは含めない。
type integrationClientView struct {
	ID         uint       `json:"id"`
	SchoolID   uint       `json:"school_id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	ClientID   string     `json:"client_id"`
	Scopes     []string   `json:"scopes"`
	Status     string     `json:"status"`
	RevokedAt  *time.Time `json:"revoked_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func toIntegrationClientView(c *models.IntegrationClient) integrationClientView {
	return integrationClientView{
		ID: c.ID, SchoolID: c.SchoolID, Name: c.Name, Kind: c.Kind, ClientID: c.ClientID,
		Scopes: integration.SplitScopes(c.Scopes), Status: c.Status,
		RevokedAt: c.RevokedAt, LastUsedAt: c.LastUsedAt, CreatedAt: c.CreatedAt,
	}
}

// List GET /api/admin/integrations/clients[?school_id=]
func (c *AdminIntegrationClientController) List(ctx echo.Context) error {
	reqCtx := ctx.Request().Context()
	adminUserID, ok := middleware.AdminUserIDFromContext(reqCtx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	restricted, allowed, err := c.schools.ResolveAccess(middleware.AdminIsPlatformFromContext(reqCtx), adminUserID)
	if err != nil {
		return httpapi.InternalError(err)
	}

	var list []models.IntegrationClient
	switch {
	case ctx.QueryParam("school_id") != "":
		schoolID, err := httpapi.RequiredUintQuery(ctx, "school_id")
		if err != nil {
			return err
		}
		if restricted && !slices.Contains(allowed, schoolID) {
			return echo.NewHTTPError(http.StatusForbidden, "school access denied")
		}
		list, err = c.svc.ListForSchools(reqCtx, []uint{schoolID})
		if err != nil {
			return httpapi.InternalError(err)
		}
	case restricted:
		// 担当校0件なら allowed が空で、一覧も空になる（fail-close）。
		list, err = c.svc.ListForSchools(reqCtx, allowed)
		if err != nil {
			return httpapi.InternalError(err)
		}
	default:
		list, err = c.svc.ListAll(reqCtx)
		if err != nil {
			return httpapi.InternalError(err)
		}
	}
	out := make([]integrationClientView, len(list))
	for i := range list {
		out[i] = toIntegrationClientView(&list[i])
	}
	return ctx.JSON(http.StatusOK, map[string]any{"clients": out, "scopes": integration.AllScopes})
}

type issueIntegrationClientRequest struct {
	SchoolID uint     `json:"school_id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Scopes   []string `json:"scopes"`
}

// Create POST /api/admin/integrations/clients
func (c *AdminIntegrationClientController) Create(ctx echo.Context) error {
	var req issueIntegrationClientRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	if req.SchoolID == 0 {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "学校を選んでください")
	}
	// 担当校かどうかを先に確かめる（担当校0件の職員はここで 403）。
	if err := httpapi.EnsureAdminSchoolAccess(ctx, c.schools, &req.SchoolID); err != nil {
		return err
	}
	if _, err := c.schools.Get(req.SchoolID); err != nil {
		if errors.Is(err, school.ErrSchoolNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "school not found")
		}
		return httpapi.InternalError(err)
	}
	actorID, _ := middleware.AdminUserIDFromContext(ctx.Request().Context())

	issued, err := c.svc.Issue(ctx.Request().Context(), integration.IssueInput{
		SchoolID: req.SchoolID, Name: req.Name, Kind: req.Kind, Scopes: req.Scopes, CreatedBy: actorID,
	})
	if err != nil {
		var ve *integration.ValidationError
		if errors.As(err, &ve) {
			return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, ve.Message)
		}
		return httpapi.InternalError(err)
	}
	view := toIntegrationClientView(issued.Client)
	// 秘密の値は入れない。
	c.audit.Record(ctx.Request().Header.Get("X-Admin-Email"), "integration_client.issue", "integration_client", issued.Client.ID, map[string]any{
		"school_id": view.SchoolID, "name": view.Name, "kind": view.Kind, "client_id": view.ClientID, "scopes": view.Scopes,
	})

	resp := map[string]any{"client": view}
	if issued.ClientSecret != "" {
		resp["client_secret"] = issued.ClientSecret
	}
	if issued.APIKey != "" {
		resp["api_key"] = issued.APIKey
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	return ctx.JSON(http.StatusCreated, resp)
}

// Revoke POST /api/admin/integrations/clients/:id/revoke
func (c *AdminIntegrationClientController) Revoke(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	reqCtx := ctx.Request().Context()
	client, err := c.svc.Get(reqCtx, id)
	if err != nil {
		return httpapi.NotFoundOrInternal(err, "integration client not found")
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(reqCtx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	allowed, err := c.schools.CanAdminAccessSchool(middleware.AdminIsPlatformFromContext(reqCtx), adminUserID, &client.SchoolID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if !allowed {
		// 担当外は存在を明かさない。
		return echo.NewHTTPError(http.StatusNotFound, "integration client not found")
	}
	revoked, changed, err := c.svc.Revoke(reqCtx, id)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if changed {
		c.audit.Record(ctx.Request().Header.Get("X-Admin-Email"), "integration_client.revoke", "integration_client", id, map[string]any{
			"school_id": revoked.SchoolID, "client_id": revoked.ClientID,
		})
	}
	return ctx.JSON(http.StatusOK, map[string]any{"client": toIntegrationClientView(revoked)})
}
