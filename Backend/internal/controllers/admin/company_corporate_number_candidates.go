package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/services/houjinbangou"

	"github.com/labstack/echo/v4"
)

// CorporateNumberSearcher は国税庁 法人番号 API の名称検索。テストでフェイクに差し替える。
type CorporateNumberSearcher interface {
	Enabled() bool
	SearchByName(ctx context.Context, name string) ([]houjinbangou.Corporation, error)
}

// SetCorporateNumberSearcher は法人番号候補の検索クライアントを注入する（SOCAIAGENT-827）。
func (c *AdminCompanyController) SetCorporateNumberSearcher(s CorporateNumberSearcher) {
	if c != nil {
		c.houjin = s
	}
}

type corporateNumberCandidate struct {
	CorporateNumber string `json:"corporate_number"`
	Name            string `json:"name"`
	Address         string `json:"address"`
	PostCode        string `json:"post_code,omitempty"`
}

// CorporateNumberCandidates GET /api/admin/companies/:id/corporate-number-candidates
//
// 社名で国税庁 API を1回だけ検索し、候補を最大10件返す。自動確定はしない。
// 保存は運営が候補を選んで、既存の企業更新 API（検査用数字つき）で行う。
func (c *AdminCompanyController) CorporateNumberCandidates(ctx echo.Context) error {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid company id")
	}
	company, err := c.repo.FindByID(uint(id))
	if err != nil {
		return httpapi.NotFoundOrInternal(err, "company not found") // DB 障害は 500
	}
	if c.houjin == nil || !c.houjin.Enabled() {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "法人番号 API が未設定のため候補を出せません。手入力してください")
	}
	if strings.TrimSpace(company.Name) == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "company name is empty")
	}
	corps, err := c.houjin.SearchByName(ctx.Request().Context(), company.Name)
	if err != nil {
		if errors.Is(err, houjinbangou.ErrNotConfigured) {
			return echo.NewHTTPError(http.StatusServiceUnavailable, "法人番号 API が未設定のため候補を出せません。手入力してください")
		}
		// 詳細はログに任せ、画面には原因の切り分けに足りる文だけ返す。
		return echo.NewHTTPError(http.StatusBadGateway, "法人番号 API の呼び出しに失敗しました。時間をおいて再度お試しください")
	}
	out := make([]corporateNumberCandidate, 0, houjinbangou.MaxCandidates)
	for _, corp := range houjinbangou.RankCandidates(corps, company.Location) {
		out = append(out, corporateNumberCandidate{
			CorporateNumber: corp.CorporateNumber, Name: corp.Name, Address: corp.Address(), PostCode: corp.PostCode,
		})
	}
	return ctx.JSON(http.StatusOK, map[string]any{"candidates": out})
}
