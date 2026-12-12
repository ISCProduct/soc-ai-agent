package company

import (
	"Backend/domain/repository"
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/ragclient"

	"github.com/labstack/echo/v4"
)

type similarCompanySearcher interface {
	Enabled() bool
	Similar(ctx context.Context, companyID uint, limit int) ([]ragclient.SimilarCompany, error)
}

type similarCompanyRepository interface {
	FindByID(id uint) (*models.Company, error)
	FindByIDs(ids []uint) ([]models.Company, error)
}

// SimilarController は保存済み文章のベクトルから類似企業を返す（SOCAIAGENT-727）。
type SimilarController struct {
	companies similarCompanyRepository
	rag       similarCompanySearcher
}

func NewSimilarController(companies similarCompanyRepository, rag similarCompanySearcher) *SimilarController {
	return &SimilarController{companies: companies, rag: rag}
}

type similarCompanyResponse struct {
	ID    uint    `json:"id"`
	Name  string  `json:"name"`
	Score float64 `json:"score"`
}

// Get は GET /api/companies/:id/similar を処理する。
func (ctrl *SimilarController) Get(ctx echo.Context) error {
	if _, ok := middleware.UserIDFromContext(ctx.Request().Context()); !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "ログインが必要です")
	}
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}
	if os.Getenv("COMPANY_SIMILAR_SEARCH_ENABLED") != "true" {
		return echo.NewHTTPError(http.StatusNotFound, "Not found")
	}
	source, err := ctrl.companies.FindByID(uint(id))
	if errors.Is(err, repository.ErrNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "Not found")
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	if source == nil || !similarCompanyVisible(source) {
		return echo.NewHTTPError(http.StatusNotFound, "Not found")
	}
	if ctrl.rag == nil || !ctrl.rag.Enabled() {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "企業検索を利用できません")
	}
	matches, err := ctrl.rag.Similar(ctx.Request().Context(), uint(id), 5)
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "企業検索を利用できません")
	}
	ids := make([]uint, 0, len(matches))
	for _, match := range matches {
		if match.CompanyID != 0 && match.CompanyID != uint(id) {
			ids = append(ids, match.CompanyID)
		}
	}
	companies, err := ctrl.companies.FindByIDs(ids)
	if err != nil {
		return httpapi.InternalError(err)
	}
	byID := make(map[uint]models.Company, len(companies))
	for _, company := range companies {
		if similarCompanyVisible(&company) {
			byID[company.ID] = company
		}
	}
	results := make([]similarCompanyResponse, 0, len(matches))
	seen := make(map[uint]struct{}, len(matches))
	for _, match := range matches {
		company, ok := byID[match.CompanyID]
		if !ok {
			continue
		}
		if _, ok := seen[company.ID]; ok {
			continue
		}
		seen[company.ID] = struct{}{}
		results = append(results, similarCompanyResponse{ID: company.ID, Name: company.Name, Score: match.Score})
	}
	return ctx.JSON(http.StatusOK, map[string]any{"companies": results})
}

func similarCompanyVisible(company *models.Company) bool {
	if company == nil || !company.IsActive {
		return false
	}
	return !company.IsGuestEntry || company.DataStatus == "published"
}
