package admin

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/services/interfaces"
	"net/http"

	"github.com/labstack/echo/v4"
)

type AdminAuditController struct {
	service interfaces.AuditLogService
}

func NewAdminAuditController(service interfaces.AuditLogService) *AdminAuditController {
	return &AdminAuditController{service: service}
}

// maxAuditLogLimit は監査ログの一覧の 1 回あたりの上限。
const maxAuditLogLimit = 200

func (c *AdminAuditController) List(ctx echo.Context) error {
	// 監査ログだけは 200 まで取れる（今までどおり）。超えたら既定値に戻さず 200 で頭打ちにする（SOCAIAGENT-973）
	limit := min(httpapi.IntQuery(ctx, "limit", 50), maxAuditLogLimit)
	logs, err := c.service.List(limit)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to fetch logs")
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"logs": logs,
	})
}
