package admin

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/models"

	"github.com/labstack/echo/v4"
)

// hintGapStore は面接傾向を出せなかった企業（interview_hint_gaps）の読み書き。
type hintGapStore interface {
	ListOpen(ctx context.Context, limit int) ([]models.InterviewHintGap, error)
	Resolve(ctx context.Context, id uint, at time.Time) (bool, error)
}

// hintGapListLimit は一覧で返す最大件数。
const hintGapListLimit = 100

// SetHintGapStore は、面接傾向を出せなかった企業の一覧APIを有効にする。
func (c *AdminCompanyController) SetHintGapStore(s hintGapStore) {
	c.hintGaps = s
}

// ListInterviewHintGaps GET /api/admin/interview-hint-gaps
// 面接練習で面接傾向を出せなかった企業（未対応のもの）を、最後に起きた順に返す。
func (c *AdminCompanyController) ListInterviewHintGaps(ctx echo.Context) error {
	if c.hintGaps == nil {
		return ctx.JSON(http.StatusOK, map[string]any{"gaps": []models.InterviewHintGap{}})
	}
	gaps, err := c.hintGaps.ListOpen(ctx.Request().Context(), hintGapListLimit)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"gaps": gaps})
}

// ResolveInterviewHintGap PATCH /api/admin/interview-hint-gaps/:id/resolve
// 企業情報を取ったなどで対応した行を一覧から外す。
func (c *AdminCompanyController) ResolveInterviewHintGap(ctx echo.Context) error {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	if c.hintGaps == nil {
		return echo.NewHTTPError(http.StatusNotFound, "not found")
	}
	ok, err := c.hintGaps.Resolve(ctx.Request().Context(), uint(id), time.Now())
	if err != nil {
		return httpapi.InternalError(err)
	}
	if !ok {
		return echo.NewHTTPError(http.StatusNotFound, "not found")
	}
	return ctx.NoContent(http.StatusNoContent)
}
