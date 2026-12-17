package user

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/services/technology"

	"github.com/labstack/echo/v4"
)

// maxTechnologyQueryLength は技術の検索語の長さの上限（文字数）。
const maxTechnologyQueryLength = 50

// TechnologyController は技術のマスター検索と、学生の技術の3段階自己評価の登録（SOCAIAGENT-920）。
type TechnologyController struct {
	service *technology.Service
}

func NewTechnologyController(service *technology.Service) *TechnologyController {
	return &TechnologyController{service: service}
}

// List GET /api/technologies?q=&limit=
// 学生（プロフィールの技術登録）と企業（必須技術の設定）の両方が使う。
func (c *TechnologyController) List(ctx echo.Context) error {
	_, isUser := httpapi.UserID(ctx)
	_, isCompany := httpapi.CompanyUserID(ctx)
	if !isUser && !isCompany {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	q := strings.TrimSpace(ctx.QueryParam("q"))
	if len([]rune(q)) > maxTechnologyQueryLength {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "検索語が長すぎます")
	}
	limit := 0
	if s := ctx.QueryParam("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "limit は整数で指定してください")
		}
		limit = n
	}
	items, err := c.service.Search(ctx.Request().Context(), q, limit)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"items": items})
}

// GetMine GET /api/users/me/technologies
func (c *TechnologyController) GetMine(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	items, err := c.service.ListForUser(ctx.Request().Context(), userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"items": items})
}

// PutMine PUT /api/users/me/technologies
// 本文は [{technology_id, level}] の配列で、登録をまるごと置き換える。[] なら全部消す。
// null・空の本文は「全部消す」と取り違えないよう 400 にする。
func (c *TechnologyController) PutMine(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	var items []technology.Item
	if err := ctx.Bind(&items); err != nil || items == nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	saved, err := c.service.ReplaceForUser(ctx.Request().Context(), userID, items)
	if err != nil {
		var ve technology.ValidationError
		if errors.As(err, &ve) {
			return httpapi.NewAPIError(http.StatusUnprocessableEntity, httpapi.ErrCodeValidationError, ve.Error())
		}
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"items": saved})
}
