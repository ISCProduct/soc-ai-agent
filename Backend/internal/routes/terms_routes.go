package routes

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/auth"
	"Backend/internal/terms"
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
)

const (
	termsStatusPath  = "/api/terms/status"
	termsConsentPath = "/api/terms/consent"
)

type termsConsentStore interface {
	NeedsConsent(context.Context, string, uint, terms.Versions, bool) (bool, error)
	Record(context.Context, string, uint, terms.Versions) error
}

type termsAccess struct {
	policy terms.Policy
	store  termsConsentStore
}

type termsContextKey struct{}

func SetupTermsRoutes(api *echo.Group, policy terms.Policy, store termsConsentStore, userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver, companySecret string, users *repositories.CompanyUserRepository) {
	consent := termsAccess{policy: policy, store: store}
	api.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := terms.WithPolicy(c.Request().Context(), policy)
			c.SetRequest(c.Request().WithContext(context.WithValue(ctx, termsContextKey{}, consent)))
			return next(c)
		}
	})

	api.GET("/terms/current", func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		return c.JSON(http.StatusOK, struct {
			terms.Versions
			RegistrationRequired bool `json:"registration_required"`
		}{policy.Versions, policy.Published()})
	})
	api.GET("/terms/document", func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		return c.JSON(http.StatusOK, map[string]string{"terms_version": policy.Terms, "body": policy.Body})
	})

	studentAuth := EchoUserAuth(userSecret, access, orgs)
	companyAuth := EchoCompanyAuth(companySecret, users)
	verify := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if c.Request().Header.Get("X-Company-User-Token") != "" {
				return companyAuth(next)(c)
			}
			return studentAuth(next)(c)
		}
	}
	api.GET("/terms/status", consent.status, verify)
	api.POST("/terms/consent", consent.record, verify, echomw.BodyLimit("4K"))
}

func (a termsAccess) status(c echo.Context) error {
	ctx := c.Request().Context()
	subject, id := termsSubject(ctx)
	required, err := a.needsConsent(ctx, subject, id)
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, struct {
		terms.Versions
		Required bool `json:"required"`
	}{a.policy.Versions, required})
}

func (a termsAccess) record(c echo.Context) error {
	var input terms.Versions
	if err := c.Bind(&input); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "同意する文書の版を確認してください")
	}
	if !a.policy.Published() || input != a.policy.Versions {
		return httpapi.NewAPIError(http.StatusConflict, "TERMS_VERSIONS_REQUIRED", terms.ErrVersionsRequired.Error())
	}
	ctx := c.Request().Context()
	subject, id := termsSubject(ctx)
	if err := a.store.Record(ctx, subject, id, input); err != nil {
		if errors.Is(err, repositories.ErrTermsSubjectIneligible) {
			return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, err.Error())
		}
		slog.ErrorContext(ctx, "terms consent write failed", "subject_type", subject)
		return httpapi.NewAPIError(http.StatusInternalServerError, httpapi.ErrCodeInternalError, "同意を保存できませんでした。もう一度お試しください")
	}
	slog.InfoContext(ctx, "terms consent saved", "subject_type", subject)
	return c.NoContent(http.StatusNoContent)
}

func termsSubject(ctx context.Context) (string, uint) {
	if id, ok := middleware.CompanyUserIDFromContext(ctx); ok {
		return models.TermsSubjectCompanyUser, id
	}
	id, _ := middleware.UserIDFromContext(ctx)
	return models.TermsSubjectUser, id
}

func (a termsAccess) needsConsent(ctx context.Context, subject string, id uint) (bool, error) {
	if !a.policy.Published() {
		return false, nil
	}
	required, err := a.store.NeedsConsent(ctx, subject, id, a.policy.Versions, a.policy.ReconsentEnabled)
	if err != nil {
		slog.ErrorContext(ctx, "terms consent status unavailable", "subject_type", subject)
		return false, httpapi.NewAPIError(http.StatusServiceUnavailable, httpapi.ErrCodeInternalError, "同意状況を確認できませんでした。もう一度お試しください")
	}
	return required, nil
}

func requireTermsConsent(c echo.Context, subject string, id uint) error {
	if c.Path() == termsStatusPath || c.Path() == termsConsentPath || c.Path() == "/api/contact" {
		return nil
	}
	ctx := c.Request().Context()
	consent, ok := ctx.Value(termsContextKey{}).(termsAccess)
	if !ok {
		return nil
	}
	required, err := consent.needsConsent(ctx, subject, id)
	if err != nil {
		return err
	}
	if required {
		return httpapi.NewAPIError(http.StatusForbidden, "TERMS_CONSENT_REQUIRED", terms.ErrVersionsRequired.Error())
	}
	return nil
}
