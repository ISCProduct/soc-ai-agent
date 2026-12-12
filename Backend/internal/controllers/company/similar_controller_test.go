package company_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/controllers/company"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/ragclient"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

type similarCompaniesRepo struct {
	rows         map[uint]models.Company
	findErr      error
	findByIDsErr error
}

func (r similarCompaniesRepo) FindByID(id uint) (*models.Company, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	row, ok := r.rows[id]
	if !ok {
		return nil, nil
	}
	return &row, nil
}
func (r similarCompaniesRepo) FindByIDs(ids []uint) ([]models.Company, error) {
	if r.findByIDsErr != nil {
		return nil, r.findByIDsErr
	}
	rows := make([]models.Company, 0, len(ids))
	for _, id := range ids {
		if row, ok := r.rows[id]; ok {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

type similarCompaniesRAG struct {
	enabled bool
	rows    []ragclient.SimilarCompany
}

func (r similarCompaniesRAG) Enabled() bool { return r.enabled }
func (r similarCompaniesRAG) Similar(context.Context, uint, int) ([]ragclient.SimilarCompany, error) {
	return r.rows, nil
}

func TestSimilarControllerRequiresAuthentication(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest("GET", "/api/companies/1/similar", nil)
	ctx := e.NewContext(req, httptest.NewRecorder())
	err := company.NewSimilarController(similarCompaniesRepo{}, similarCompaniesRAG{enabled: true}).Get(ctx)
	require.Equal(t, 401, err.(*echo.HTTPError).Code)
}

func TestSimilarControllerReturnsOnlyVisibleCompaniesInVectorOrder(t *testing.T) {
	t.Setenv("COMPANY_SIMILAR_SEARCH_ENABLED", "true")
	e := echo.New()
	req := httptest.NewRequest("GET", "/api/companies/1/similar", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(7)))
	res := httptest.NewRecorder()
	ctx := e.NewContext(req, res)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	repo := similarCompaniesRepo{rows: map[uint]models.Company{
		1: {ID: 1, Name: "基準企業", IsActive: true},
		2: {ID: 2, Name: "類似企業", IsActive: true},
		3: {ID: 3, Name: "停止企業", IsActive: false},
	}}
	rag := similarCompaniesRAG{enabled: true, rows: []ragclient.SimilarCompany{
		{CompanyID: 3, Score: 0.99}, {CompanyID: 1, Score: 0.98}, {CompanyID: 2, Score: 0.9},
	}}
	err := company.NewSimilarController(repo, rag).Get(ctx)
	require.NoError(t, err)
	require.Equal(t, `{"companies":[{"id":2,"name":"類似企業","score":0.9}]}`+"\n", res.Body.String())
}

func TestSimilarControllerCanBeDisabledDuringRollout(t *testing.T) {
	t.Setenv("COMPANY_SIMILAR_SEARCH_ENABLED", "false")
	e := echo.New()
	req := httptest.NewRequest("GET", "/api/companies/1/similar", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(7)))
	ctx := e.NewContext(req, httptest.NewRecorder())
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	err := company.NewSimilarController(similarCompaniesRepo{rows: map[uint]models.Company{1: {ID: 1, IsActive: true}}}, similarCompaniesRAG{enabled: true}).Get(ctx)
	require.Equal(t, 404, err.(*echo.HTTPError).Code)
}

func TestSimilarControllerReturnsInternalErrorForCompanyDatabaseFailure(t *testing.T) {
	t.Setenv("COMPANY_SIMILAR_SEARCH_ENABLED", "true")
	e := echo.New()
	req := httptest.NewRequest("GET", "/api/companies/1/similar", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(7)))
	ctx := e.NewContext(req, httptest.NewRecorder())
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	err := company.NewSimilarController(
		similarCompaniesRepo{findErr: errors.New("database unavailable")},
		similarCompaniesRAG{enabled: true},
	).Get(ctx)
	httpErr := err.(*echo.HTTPError)
	require.Equal(t, http.StatusInternalServerError, httpErr.Code)
}

func TestSimilarControllerReturnsNotFoundForMissingCompany(t *testing.T) {
	t.Setenv("COMPANY_SIMILAR_SEARCH_ENABLED", "true")
	e := echo.New()
	req := httptest.NewRequest("GET", "/api/companies/1/similar", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(7)))
	ctx := e.NewContext(req, httptest.NewRecorder())
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	err := company.NewSimilarController(
		similarCompaniesRepo{findErr: repository.ErrNotFound}, similarCompaniesRAG{enabled: true},
	).Get(ctx)
	require.Equal(t, http.StatusNotFound, err.(*echo.HTTPError).Code)
}
