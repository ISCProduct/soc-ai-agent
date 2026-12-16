// Package integration は学校向け外部 API のハンドラ（SOCAIAGENT-857）。
//
// 認証・学校の決定・権限の確認は routes.EchoIntegrationAuth が行う。
// ハンドラはリクエストの学校 ID を一切読まない。
package integration

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/integration"

	"github.com/labstack/echo/v4"
)

// Controller は外部 API のハンドラ。
type Controller struct {
	svc *integration.Service
}

func NewController(svc *integration.Service) *Controller {
	return &Controller{svc: svc}
}

// oauthError は RFC 6749 5.2 の形式のエラー応答。
func oauthError(c echo.Context, status int, code, description string) error {
	noStore(c)
	if status == http.StatusUnauthorized {
		c.Response().Header().Set("WWW-Authenticate", `Basic realm="integrations"`)
	}
	return c.JSON(status, map[string]string{"error": code, "error_description": description})
}

// noStore はトークン・秘密を含む応答をキャッシュさせない（RFC 6749 5.1）。
func noStore(c echo.Context) {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Pragma", "no-cache")
}

// Token POST /api/integrations/oauth/token
//
// OAuth 2.0 client credentials。クライアント認証は HTTP Basic か、本文の client_id / client_secret。
// 秘密がアクセスログに残らないよう、URL のクエリは読まない（c.FormValue はクエリも見るため PostFormValue を使う）。
func (h *Controller) Token(c echo.Context) error {
	form := c.Request().PostFormValue
	if form("grant_type") != "client_credentials" {
		return oauthError(c, http.StatusBadRequest, "unsupported_grant_type", "grant_type は client_credentials のみ使えます")
	}
	clientID, secret, basic := c.Request().BasicAuth()
	if !basic {
		clientID, secret = form("client_id"), form("client_secret")
	}
	if clientID == "" || secret == "" {
		return oauthError(c, http.StatusBadRequest, "invalid_request", "client_id と client_secret が必要です")
	}
	// 総当たり対策。client_id と IP の両方で数える（client_id だけだと値を変えて回避できる）。
	ip := middleware.GetClientIP(c.Request())
	if !middleware.IntegrationRateLimiter.Allow("token:ip:"+ip) || !middleware.IntegrationRateLimiter.Allow("token:client:"+clientID) {
		return oauthError(c, http.StatusTooManyRequests, "slow_down", "リクエストが多すぎます。しばらく待ってから再試行してください")
	}

	token, scopes, err := h.svc.IssueToken(c.Request().Context(), clientID, secret, form("scope"))
	switch {
	case errors.Is(err, integration.ErrInvalidClient):
		return oauthError(c, http.StatusUnauthorized, "invalid_client", "クライアント認証に失敗しました")
	case errors.Is(err, integration.ErrInvalidScope):
		return oauthError(c, http.StatusBadRequest, "invalid_scope", "許可されていない権限が含まれています")
	case errors.Is(err, integration.ErrTokenUnavailable):
		return oauthError(c, http.StatusServiceUnavailable, "temporarily_unavailable", "トークンを発行できません")
	case err != nil:
		httpapi.LogError(err)
		return oauthError(c, http.StatusInternalServerError, "server_error", "内部エラーが発生しました")
	}
	noStore(c)
	return c.JSON(http.StatusOK, map[string]any{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int(integration.TokenTTL.Seconds()),
		"scope":        strings.Join(scopes, " "),
	})
}

var corporateNumberPattern = regexp.MustCompile(`^[0-9]{13}$`)

const maxCompanyNameLength = 255

type companyView struct {
	ID              uint   `json:"id"`
	Name            string `json:"name"`
	CorporateNumber string `json:"corporate_number"`
}

// Companies GET /api/integrations/v1/companies?corporate_number=&name=
//
// 会社を特定する。法人番号があればそれだけで引き、無ければ社名の完全一致で引く。
func (h *Controller) Companies(c echo.Context) error {
	number := strings.TrimSpace(c.QueryParam("corporate_number"))
	name := strings.TrimSpace(c.QueryParam("name"))
	switch {
	case number == "" && name == "":
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "corporate_number か name を指定してください")
	case number != "" && !corporateNumberPattern.MatchString(number):
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "corporate_number は13桁の数字で指定してください")
	case number == "" && utf8.RuneCountInString(name) > maxCompanyNameLength:
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "name が長すぎます")
	}
	list, err := h.svc.LookupCompanies(c.Request().Context(), number, name)
	if err != nil {
		return httpapi.InternalError(err)
	}
	out := make([]companyView, len(list))
	for i, co := range list {
		out[i] = companyView{ID: co.ID, Name: co.Name, CorporateNumber: co.CorporateNumber}
	}
	return c.JSON(http.StatusOK, map[string]any{"companies": out})
}
