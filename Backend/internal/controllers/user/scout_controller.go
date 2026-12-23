package user

import (
	"context"
	"errors"
	"net/http"
	"time"

	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/models"
	"Backend/internal/services/companyportal"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
)

type studentScoutService interface {
	ListStudentScouts(userID uint, limit, offset int) ([]companyportal.StudentScoutView, int64, error)
	MarkViewed(userID, scoutID uint) (*models.Scout, error)
	Accept(ctx context.Context, userID, scoutID uint, shareEmail bool) (*models.Scout, error)
	Decline(userID, scoutID uint) (*models.Scout, error)
	BlockCompany(userID, companyID uint) error
	ListBlockedCompanies(ctx context.Context, userID uint) ([]repository.BlockedCompany, error)
	ContactShareEnabledFor(userID uint) (bool, error)
}

// StudentScoutController は学生側のスカウト受信・辞退・ブロック（#1095）。
type StudentScoutController struct {
	scouts studentScoutService
}

func NewStudentScoutController(scouts studentScoutService) *StudentScoutController {
	return &StudentScoutController{scouts: scouts}
}

type studentScoutItem struct {
	ID          uint   `json:"id"`
	CompanyID   uint   `json:"company_id"`
	CompanyName string `json:"company_name"`
	// JobTitle は添えられた求人が今も公開中のときだけ入る（SOCAIAGENT-1045）。
	JobTitle  string `json:"job_title,omitempty"`
	Message   string `json:"message"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	// ContactSharedAt はこの企業へメールアドレスを開示した日時。未開示なら null。
	ContactSharedAt *string `json:"contact_shared_at"`
}

// blockedCompanyItem はブロック中の企業（SOCAIAGENT-1019）。企業の情報は ID と企業名だけ返す。
// 名前が取れない企業は空文字で、画面側で「退会した企業」と出す。
type blockedCompanyItem struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

func formatOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.Format(time.RFC3339)
	return &v
}

func toStudentScoutItem(v companyportal.StudentScoutView) studentScoutItem {
	return studentScoutItem{
		ID:          v.ID,
		CompanyID:   v.CompanyID,
		CompanyName: v.CompanyName,
		JobTitle:    v.JobTitle,
		Message:     v.Message,
		Status:      v.Status,
		CreatedAt:   v.CreatedAt.Format(time.RFC3339),

		ContactSharedAt: formatOptionalTime(v.ContactSharedAt),
	}
}

// List GET /api/user/scouts
func (c *StudentScoutController) List(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	items, total, err := c.scouts.ListStudentScouts(
		userID,
		httpapi.LimitQuery(ctx, "limit", 30),
		httpapi.IntQuery(ctx, "offset", 0),
	)
	if err != nil {
		return mapStudentScoutError(err)
	}
	out := make([]studentScoutItem, len(items))
	for i := range items {
		out[i] = toStudentScoutItem(items[i])
	}
	blocked, err := c.scouts.ListBlockedCompanies(ctx.Request().Context(), userID)
	if err != nil {
		return mapStudentScoutError(err)
	}
	blockedIDs := make([]uint, len(blocked))
	blockedItems := make([]blockedCompanyItem, len(blocked))
	for i, b := range blocked {
		blockedIDs[i] = b.ID
		blockedItems[i] = blockedCompanyItem{ID: b.ID, Name: b.Name}
	}
	shareEnabled, err := c.scouts.ContactShareEnabledFor(userID)
	if err != nil {
		return mapStudentScoutError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"items": out,
		"total": total,
		// blocked_company_ids は古い画面のために残す。今の画面は企業名つきの blocked_companies を使う（SOCAIAGENT-1019）
		"blocked_company_ids": blockedIDs,
		"blocked_companies":   blockedItems,
		// 承諾時にメール開示の同意欄を出すか（SOCAIAGENT-897）。ゲストには出さない。
		"contact_share_enabled": shareEnabled,
	})
}

// View POST /api/user/scouts/:id/view
func (c *StudentScoutController) View(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	id, apiErr := httpapi.UintParam(ctx, "id")
	if apiErr != nil {
		return apiErr
	}
	scout, err := c.scouts.MarkViewed(userID, id)
	if err != nil {
		return mapStudentScoutError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"id":         scout.ID,
		"status":     scout.Status,
		"message":    scout.Message,
		"company_id": scout.CompanyID,
		"created_at": scout.CreatedAt.Format(time.RFC3339),
	})
}

type acceptScoutBody struct {
	// ShareEmail はこの企業へメールアドレスを開示することへの同意（SOCAIAGENT-897）。省略時は同意なし。
	ShareEmail bool `json:"share_email"`
}

// Accept POST /api/user/scouts/:id/accept
// 承諾すると、その企業の学生検索・スカウト一覧に氏名が見えるようになる。
// share_email=true なら、その企業にだけメールアドレスも開示する（取り消せない）。
func (c *StudentScoutController) Accept(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	id, apiErr := httpapi.UintParam(ctx, "id")
	if apiErr != nil {
		return apiErr
	}
	var body acceptScoutBody
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "リクエストの形式が正しくありません")
	}
	scout, err := c.scouts.Accept(ctx.Request().Context(), userID, id, body.ShareEmail)
	if err != nil {
		return mapStudentScoutError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"id":                scout.ID,
		"status":            scout.Status,
		"contact_shared_at": formatOptionalTime(scout.ContactSharedAt),
	})
}

// Decline POST /api/user/scouts/:id/decline
func (c *StudentScoutController) Decline(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	id, apiErr := httpapi.UintParam(ctx, "id")
	if apiErr != nil {
		return apiErr
	}
	scout, err := c.scouts.Decline(userID, id)
	if err != nil {
		return mapStudentScoutError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"id":     scout.ID,
		"status": scout.Status,
	})
}

type blockCompanyBody struct {
	CompanyID uint `json:"company_id"`
}

// BlockCompany POST /api/user/scout-blocks
func (c *StudentScoutController) BlockCompany(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	var body blockCompanyBody
	if err := ctx.Bind(&body); err != nil || body.CompanyID == 0 {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "company_id は必須です")
	}
	if err := c.scouts.BlockCompany(userID, body.CompanyID); err != nil {
		return mapStudentScoutError(err)
	}
	return ctx.NoContent(http.StatusNoContent)
}

func mapStudentScoutError(err error) error {
	var ve *shared.ValidationError
	switch {
	case errors.Is(err, companyportal.ErrScoutNotFound), errors.Is(err, shared.ErrNotFound):
		return httpapi.NewAPIError(http.StatusNotFound, httpapi.ErrCodeNotFound, "スカウトが見つかりません")
	case errors.Is(err, shared.ErrForbidden):
		return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "権限がありません")
	case errors.As(err, &ve):
		return httpapi.NewAPIError(http.StatusUnprocessableEntity, httpapi.ErrCodeValidationError, ve.Message)
	default:
		return httpapi.InternalError(err)
	}
}
