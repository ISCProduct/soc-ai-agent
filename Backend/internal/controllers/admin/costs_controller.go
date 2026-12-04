package admin

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/repositories"
	"Backend/internal/services/costs"
	"Backend/internal/services/interfaces"
	interviewsvc "Backend/internal/services/interview"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

type AdminCostsController struct {
	costService          interfaces.APICostService
	realtimeUsageService interfaces.RealtimeUsageService
	interviewCapacity    InterviewCapacityReader
	orgNames             OrganizationNameReader
	searchBudgetService  interfaces.CompanySearchBudgetService
}

// InterviewCapacityReader は面接の全体同時数と上限を読む（SOCAIAGENT-823）。
type InterviewCapacityReader interface {
	Active(ctx context.Context) (int64, error)
	Limit() int64
	OrgLimit() int64
	// ActiveByOrg は学校ごとの現在の同時数（多い順、上位 n 校）。
	ActiveByOrg(ctx context.Context, n int) ([]interviewsvc.OrgActive, error)
}

// OrganizationNameReader は組織IDから組織名を引く。
type OrganizationNameReader interface {
	NamesByIDs(ctx context.Context, ids []uint) (map[uint]string, error)
}

// SetOrganizationNames は学校別の同時数に出す組織名の取得元を注入する（オプション）。
func (c *AdminCostsController) SetOrganizationNames(r OrganizationNameReader) { c.orgNames = r }

// interviewCapacityTopOrgs は管理画面に出す学校別の同時数の上位校数。
const interviewCapacityTopOrgs = 10

type orgCapacityRow struct {
	OrganizationID   uint   `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
	Active           int64  `json:"active"`
}

// interviewCapacityPayload は interview_capacity を組み立てる。学校別の取得に失敗しても全体は返す。
func (c *AdminCostsController) interviewCapacityPayload(ctx context.Context) map[string]any {
	// 取得に失敗しても集計全体は返す。active は -1 で「不明」を表す。
	active, aerr := c.interviewCapacity.Active(ctx)
	if aerr != nil {
		active = -1
	}
	rows := []orgCapacityRow{}
	if byOrg, err := c.interviewCapacity.ActiveByOrg(ctx, interviewCapacityTopOrgs); err == nil {
		ids := make([]uint, 0, len(byOrg))
		for _, o := range byOrg {
			ids = append(ids, o.OrganizationID)
		}
		names := map[uint]string{}
		if c.orgNames != nil {
			if m, nerr := c.orgNames.NamesByIDs(ctx, ids); nerr == nil {
				names = m
			}
		}
		for _, o := range byOrg {
			rows = append(rows, orgCapacityRow{o.OrganizationID, names[o.OrganizationID], o.Active})
		}
	}
	return map[string]any{
		"active":    active,
		"limit":     c.interviewCapacity.Limit(),
		"org_limit": c.interviewCapacity.OrgLimit(),
		"orgs":      rows,
	}
}

// SetInterviewCapacity は管理画面に出す面接の同時数の取得元を注入する（オプション）。
func (c *AdminCostsController) SetInterviewCapacity(r InterviewCapacityReader) {
	c.interviewCapacity = r
}

func NewAdminCostsController(costService interfaces.APICostService, realtimeUsageService interfaces.RealtimeUsageService, searchBudget ...interfaces.CompanySearchBudgetService) *AdminCostsController {
	ctrl := &AdminCostsController{
		costService:          costService,
		realtimeUsageService: realtimeUsageService,
	}
	if len(searchBudget) > 0 {
		ctrl.searchBudgetService = searchBudget[0]
	}
	return ctrl
}

// Summary handles GET /api/admin/costs/summary
func (c *AdminCostsController) Summary(ctx echo.Context) error {
	monthTotal, err := c.costService.GetCurrentMonthTotal()
	if err != nil {
		return httpapi.InternalError(err)
	}
	realtimeMonthTotal := 0.0
	activeConnections := int64(0)
	realtimeUsers := []costs.RealtimeUserSummary{}
	if c.realtimeUsageService != nil {
		realtimeMonthTotal, err = c.realtimeUsageService.CurrentMonthTotalCost()
		if err != nil {
			return httpapi.InternalError(err)
		}
		activeConnections, err = c.realtimeUsageService.CurrentActiveCount()
		if err != nil {
			return httpapi.InternalError(err)
		}
		realtimeUsers, err = c.realtimeUsageService.GetUserBreakdown(30, 20)
		if err != nil {
			return httpapi.InternalError(err)
		}
	}

	since30d := time.Now().UTC().AddDate(0, 0, -30)
	modelBreakdown, err := c.costService.GetModelBreakdown(since30d)
	if err != nil {
		return httpapi.InternalError(err)
	}

	payload := map[string]any{
		"current_month_cost_usd": monthTotal,
		"model_breakdown":        modelBreakdown,
		"realtime": map[string]any{
			"current_month_cost_usd": realtimeMonthTotal,
			"active_connections":     activeConnections,
			"user_breakdown":         realtimeUsers,
		},
	}
	if c.interviewCapacity != nil {
		payload["interview_capacity"] = c.interviewCapacityPayload(ctx.Request().Context())
	}
	if c.searchBudgetService != nil {
		if status, serr := c.searchBudgetService.Status(); serr == nil {
			payload["company_search"] = status
		}
	}

	return ctx.JSON(http.StatusOK, payload)
}

// Breakdown handles GET /api/admin/costs/breakdown?by=feature&days=30
//
// 機能別・プロバイダ別・モデル別・組織別の内訳を返す（#1294）。
// ローカル推論はコスト0で記録されるため、件数とレイテンシで「0円化できている量」を見る。
func (c *AdminCostsController) Breakdown(ctx echo.Context) error {
	dim := repositories.BreakdownDimension(strings.TrimSpace(ctx.QueryParam("by")))
	if dim == "" {
		dim = repositories.BreakdownByFeature
	}
	// クエリパラメータをそのまま SQL の列名にしないための検査。
	if !repositories.IsValidBreakdownDimension(dim) {
		return echo.NewHTTPError(http.StatusBadRequest, "by must be one of: feature, provider, model, organization")
	}

	days := httpapi.IntQuery(ctx, "days", 30)
	if days > 90 {
		days = 90
	}
	if days < 1 {
		days = 1
	}

	since := time.Now().UTC().AddDate(0, 0, -days)
	rows, err := c.costService.GetUsageBreakdown(ctx.Request().Context(), since, dim)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"by":        string(dim),
		"days":      days,
		"breakdown": rows,
	})
}

// Daily handles GET /api/admin/costs/daily?days=30
func (c *AdminCostsController) Daily(ctx echo.Context) error {
	days := httpapi.IntQuery(ctx, "days", 30)
	if days > 90 {
		days = 90
	}
	rows, err := c.costService.GetDailyCosts(days)
	if err != nil {
		return httpapi.InternalError(err)
	}
	realtimeRows := []costs.RealtimeDailySummary{}
	if c.realtimeUsageService != nil {
		realtimeRows, err = c.realtimeUsageService.GetDailyUsage(days)
		if err != nil {
			return httpapi.InternalError(err)
		}
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"daily":          rows,
		"realtime_daily": realtimeRows,
	})
}

// Monthly handles GET /api/admin/costs/monthly?months=12
func (c *AdminCostsController) Monthly(ctx echo.Context) error {
	months := httpapi.IntQuery(ctx, "months", 12)
	if months > 24 {
		months = 24
	}
	rows, err := c.costService.GetMonthlyCosts(months)
	if err != nil {
		return httpapi.InternalError(err)
	}
	realtimeRows := []costs.RealtimeMonthlySummary{}
	if c.realtimeUsageService != nil {
		realtimeRows, err = c.realtimeUsageService.GetMonthlyUsage(months)
		if err != nil {
			return httpapi.InternalError(err)
		}
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"monthly":          rows,
		"realtime_monthly": realtimeRows,
	})
}
