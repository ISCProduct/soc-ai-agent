package admin

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/services/admin"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// AdminVectorController は RAG ベクトルDB管理 API の HTTP 入口。
// 外部呼び出しは AdminVectorService に委譲する。
type AdminVectorController struct {
	svc *admin.AdminVectorService
}

func NewAdminVectorController(svc *admin.AdminVectorService) *AdminVectorController {
	if svc == nil {
		svc = admin.NewAdminVectorService()
	}
	return &AdminVectorController{svc: svc}
}

// Status handles GET /api/admin/vector/status?company=
func (c *AdminVectorController) Status(ctx echo.Context) error {
	if !c.svc.Configured() {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "RAG_REVIEW_URL is not configured")
	}
	result, err := c.svc.Status(ctx.Request().Context(), ctx.QueryParam("company"))
	if err != nil {
		return ragGatewayError(err)
	}
	return ctx.JSON(result.StatusCode, result.Payload)
}

// Reembed handles POST /api/admin/vector/reembed
func (c *AdminVectorController) Reembed(ctx echo.Context) error {
	if !c.svc.Configured() {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "RAG_REVIEW_URL is not configured")
	}
	body, err := io.ReadAll(ctx.Request().Body)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	result, err := c.svc.Reembed(ctx.Request().Context(), body)
	if err != nil {
		return ragGatewayError(err)
	}
	return ctx.JSON(result.StatusCode, result.Payload)
}

// ReindexCompanyResearch handles POST /api/admin/vector/company-research/reindex.
func (c *AdminVectorController) ReindexCompanyResearch(ctx echo.Context) error {
	if !c.svc.Configured() {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "RAG_REVIEW_URL is not configured")
	}
	result, err := c.svc.QueueCompanyResearchReindex(ctx.Request().Context())
	if err != nil {
		loggedErr := httpapi.InternalError(err)
		if errors.Is(err, admin.ErrCompanyResearchReindexQueue) {
			return echo.NewHTTPError(http.StatusInternalServerError,
				"RAG索引を削除しましたが再登録を予約できませんでした。DB復旧後にこのAPIを再実行してください。").SetInternal(loggedErr)
		}
		if errors.Is(err, admin.ErrCompanyResearchResetUnknown) {
			return echo.NewHTTPError(http.StatusInternalServerError,
				"RAG索引の削除結果を確認できませんでした。削除済みの可能性があるため、このAPIを再実行してください。").SetInternal(loggedErr)
		}
		return loggedErr
	}
	return ctx.JSON(result.StatusCode, result.Payload)
}

// 未使用インポート回避（strings は QueryParam 周りで将来使う可能性があったが Status では不要）
var _ = strings.TrimSpace

// ragGatewayError は RAG（ベクトルDB）への呼び出しの失敗を返す（SOCAIAGENT-971）。
// 共通のエラーハンドラ（httpapi.InternalError）を通して原因をログに残し、AI のタイムアウト（504）・
// AI 未設定（503）・検索予算の超過（429）はそのまま返す。それ以外は RAG 側の失敗なので、これまでどおり 502 にし、
// 本文には内部のエラー文ではなく日本語の固定文言を返す。
func ragGatewayError(err error) error {
	mapped := httpapi.InternalError(err)
	var he *echo.HTTPError
	if errors.As(mapped, &he) && he.Code == http.StatusInternalServerError {
		return httpapi.NewAPIError(http.StatusBadGateway, httpapi.ErrCodeBadGateway,
			"ベクトルDBとの通信に失敗しました。時間をおいて再度お試しください。")
	}
	return mapped
}
