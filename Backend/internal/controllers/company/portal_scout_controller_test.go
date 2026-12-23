package company

import (
	"errors"
	"net/http"
	"testing"

	"Backend/internal/services/companyportal"

	"github.com/labstack/echo/v4"
)

// SOCAIAGENT-694: 企業ごとの送信上限の超過は 429 で返す（500 にしない）。
func TestMapScoutError_QuotaExceeded(t *testing.T) {
	err := mapScoutError(companyportal.ErrScoutQuotaExceeded)
	var he *echo.HTTPError
	if !errors.As(err, &he) || he.Code != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %v", err)
	}
}

// SOCAIAGENT-1045: 添えられない求人は 400。他社・非公開・削除済み・存在しないで文面を変えない。
func TestMapScoutError_JobUnavailable(t *testing.T) {
	err := mapScoutError(companyportal.ErrScoutJobUnavailable)
	var he *echo.HTTPError
	if !errors.As(err, &he) || he.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %v", err)
	}
}

func TestToCompanyScoutResponse_JobTitle(t *testing.T) {
	r := toCompanyScoutResponse(companyportal.CompanyScoutView{JobTitle: "Webエンジニア"})
	if r.JobTitle != "Webエンジニア" {
		t.Fatalf("job_title = %q", r.JobTitle)
	}
}
