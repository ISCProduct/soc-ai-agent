package admin

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/auth"
	"Backend/internal/services/interfaces"
	"Backend/internal/services/school"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

const maxAdminUsersOffset = 10000

type AdminUserController struct {
	repo     repository.UserRepository
	audit    interfaces.AuditLogService
	deletion *auth.UserDeletionService
	schools  *school.SchoolService
}

func NewAdminUserController(repo repository.UserRepository, audit interfaces.AuditLogService) *AdminUserController {
	return &AdminUserController{repo: repo, audit: audit}
}

// SetDeletionService は管理者によるユーザー削除で使用するカスケードサービスを設定する
func (c *AdminUserController) SetDeletionService(deletion *auth.UserDeletionService) {
	c.deletion = deletion
}

// SetSchoolService は担当校スコープの検証に使うサービスを設定する(#980/#981)
func (c *AdminUserController) SetSchoolService(schools *school.SchoolService) {
	c.schools = schools
}

// ensureSchoolAccess は、対象ユーザーが呼び出し元admin(担当校制限がある場合)の担当校に
// 属するかを検証する共通ヘルパーへの薄いラッパー。
func (c *AdminUserController) ensureSchoolAccess(ctx echo.Context, target *models.User) error {
	return httpapi.EnsureAdminSchoolAccessForUser(ctx, c.schools, target.OrganizationID, target.SchoolID)
}

type adminUserResponse struct {
	ID          uint   `json:"id"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	IsGuest     bool   `json:"is_guest"`
	IsAdmin     bool   `json:"is_admin"`
	IsStaff     bool   `json:"is_staff"`
	TargetLevel string `json:"target_level"`
	SchoolName  string `json:"school_name"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func toAdminUserResponse(u *models.User) adminUserResponse {
	return adminUserResponse{
		ID:          u.ID,
		Email:       u.Email,
		Name:        u.Name,
		IsGuest:     u.IsGuest,
		IsAdmin:     u.IsAdmin,
		IsStaff:     u.HasStaffRole(),
		TargetLevel: u.TargetLevel,
		SchoolName:  u.SchoolName,
		CreatedAt:   u.CreatedAt.Format(timeLayout()),
		UpdatedAt:   u.UpdatedAt.Format(timeLayout()),
	}
}

type adminUserUpdateRequest struct {
	IsAdmin     *bool   `json:"is_admin"`
	IsStaff     *bool   `json:"is_staff"`
	Name        *string `json:"name"`
	TargetLevel *string `json:"target_level"`
	SchoolName  *string `json:"school_name"`
}

// List GET /api/admin/users
func (c *AdminUserController) List(ctx echo.Context) error {
	const maxOffset = 10000 // DoS対策: 巨大オフセットによるフルスキャンを防ぐ（#332）
	// limit は 100 で頭打ち（未指定・0・数値以外は既定値）。100 を超えたら既定値に戻していたのを他の一覧と揃えた（SOCAIAGENT-973）
	limit := httpapi.LimitQuery(ctx, "limit", 25)
	offset := 0
	if o, err := strconv.Atoi(ctx.QueryParam("offset")); err == nil && o >= 0 {
		if o > maxOffset {
			o = maxOffset
		}
		offset = o
	}
	query := strings.TrimSpace(ctx.QueryParam("q"))
	schoolID, err := httpapi.AdminSchoolFilter(ctx)
	if err != nil {
		return err
	}

	users, total, err := c.repo.ListUsersPaged(limit, offset, query, schoolID)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to fetch users")
	}
	resp := make([]adminUserResponse, 0, len(users))
	for i := range users {
		resp = append(resp, toAdminUserResponse(&users[i]))
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"users":  resp,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// isRestrictedAdmin は呼び出し元が担当校を持つ管理者(制限admin)かを返す(#1157)。
func (c *AdminUserController) isRestrictedAdmin(ctx echo.Context) (bool, error) {
	if c.schools == nil {
		return false, echo.NewHTTPError(http.StatusInternalServerError, "school access check is not configured")
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return false, echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	isPlatform := middleware.AdminIsPlatformFromContext(ctx.Request().Context())
	restricted, _, err := c.schools.ResolveAccess(isPlatform, adminUserID)
	if err != nil {
		return false, httpapi.InternalError(err)
	}
	return restricted, nil
}

// denyIfRestricted は呼び出し元が担当校を持つ管理者(制限admin)なら 403 を返す(#1157)。
func (c *AdminUserController) denyIfRestricted(ctx echo.Context, message string) error {
	restricted, err := c.isRestrictedAdmin(ctx)
	if err != nil {
		return err
	}
	if restricted {
		return echo.NewHTTPError(http.StatusForbidden, message)
	}
	return nil
}

// Update PUT /api/admin/users/:id
func (c *AdminUserController) Update(ctx echo.Context) error {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid user id")
	}
	var payload adminUserUpdateRequest
	if err := ctx.Bind(&payload); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid payload")
	}
	user, err := c.repo.GetUserByID(uint(id))
	if err != nil {
		// 見つからないときは (nil, nil) が返るので、err は DB 障害。404 にせず 500 にする（SOCAIAGENT-776）
		return httpapi.InternalError(err)
	}
	if user == nil {
		return echo.NewHTTPError(http.StatusNotFound, "user not found")
	}
	if err := c.ensureSchoolAccess(ctx, user); err != nil {
		return err
	}
	// 書くのはリクエストに含まれていた項目だけ（SOCAIAGENT-968）。読んだ時点の値で書き戻すと、
	// その間に別の管理者が外した権限・ロールが戻ってしまう。
	var changes repository.AdminUserChanges
	if payload.IsAdmin != nil {
		// 担当校を持つ管理者(先生)が自校の生徒に is_admin を付けると、その生徒は
		// admin_school_memberships が0件のため ResolveAdminAccess の仕様
		// (0件=無制限のプラットフォーム管理者)により全校アクセスを得てしまう(#1157)。
		// 権限そのものの変更は無制限管理者に限る。
		if err := c.denyIfRestricted(ctx, "管理者権限の変更は無制限管理者のみ可能です"); err != nil {
			return err
		}
		changes.IsAdmin = payload.IsAdmin
	}
	if payload.IsStaff != nil {
		// 職員ロールの付与/剥奪は管理エリアへのアクセス権の変更そのもの。
		// is_admin と同じく、無制限管理者に限る(担当校を持つ制限adminが自校の生徒を
		// 職員に昇格させて越権させるのを防ぐ)。
		if err := c.denyIfRestricted(ctx, "職員ロールの変更は無制限管理者のみ可能です"); err != nil {
			return err
		}
		role := models.UserRoleStudent
		if *payload.IsStaff {
			role = models.UserRoleStaff
		}
		changes.Role = &role
	}
	if payload.Name != nil {
		name := strings.TrimSpace(*payload.Name)
		changes.Name = &name
	}
	if payload.TargetLevel != nil {
		level := strings.TrimSpace(*payload.TargetLevel)
		if level != "" && level != "新卒" && level != "中途" {
			return echo.NewHTTPError(http.StatusBadRequest, "target_level must be 新卒 or 中途")
		}
		changes.TargetLevel = &level
	}
	if payload.SchoolName != nil {
		schoolName := strings.TrimSpace(*payload.SchoolName)
		changes.SchoolName = &schoolName
	}
	// 担当校に限られる管理者は、担当校かを確かめたときの所属を保存の条件にする（SOCAIAGENT-1051）。
	// 確かめた後に所属が変わって担当外になった利用者を、そのまま書き換えないため。
	restricted, err := c.isRestrictedAdmin(ctx)
	if err != nil {
		return err
	}
	if restricted {
		changes.Scope = &repository.AdminUserScope{OrganizationID: user.OrganizationID, SchoolID: user.SchoolID}
	}
	updated, err := c.repo.AdminUpdateUser(ctx.Request().Context(), user.ID, changes)
	if errors.Is(err, repository.ErrUserScopeChanged) {
		return echo.NewHTTPError(http.StatusConflict, "所属が変わったため保存しませんでした。一覧を読み込み直してください")
	}
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to update user")
	}
	if !updated {
		// 読んだ後に退会した。退会した行は書き換えない（SOCAIAGENT-968）
		return echo.NewHTTPError(http.StatusConflict, "user has been withdrawn")
	}
	// 監査ログには、このリクエストで変えた項目だけを残す。応答は、書いた内容と同じ changes から作る（SOCAIAGENT-968）
	changes.ApplyTo(user)
	actor := ctx.Request().Header.Get("X-Admin-Email")
	c.audit.Record(actor, "user.update", "user", user.ID, changes.AuditFields())
	return ctx.JSON(http.StatusOK, toAdminUserResponse(user))
}

// Delete DELETE /api/admin/users/:id
// 管理者によるユーザー退会（論理削除）。関連データと S3 は保持期間後に物理削除される。
func (c *AdminUserController) Delete(ctx echo.Context) error {
	if c.deletion == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "user deletion is not configured")
	}
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid user id")
	}
	user, err := c.repo.GetUserByID(uint(id))
	if err != nil {
		// 見つからないときは (nil, nil) が返るので、err は DB 障害。404 にせず 500 にする（SOCAIAGENT-776）
		return httpapi.InternalError(err)
	}
	if user == nil {
		return echo.NewHTTPError(http.StatusNotFound, "user not found")
	}
	if err := c.ensureSchoolAccess(ctx, user); err != nil {
		return err
	}
	// 退会は is_admin を false にするため、管理者アカウントの退会は「権限の変更」と同じ影響を持つ。
	// 制限adminが同僚の管理者や（users.school_id が偶然一致した）無制限管理者を降格させられないようにする(#1157)
	if user.IsAdmin {
		if err := c.denyIfRestricted(ctx, "管理者アカウントの退会は無制限管理者のみ可能です"); err != nil {
			return err
		}
	}
	if user.IsWithdrawn() {
		return echo.NewHTTPError(http.StatusConflict, "account already withdrawn")
	}
	actor := strings.TrimSpace(ctx.Request().Header.Get("X-Admin-Email"))
	if err := c.deletion.DeleteUser(uint(id), auth.UserDeletionActor{Kind: "admin", Email: actor}); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "user not found")
		}
		if errors.Is(err, auth.ErrAlreadyWithdrawn) {
			return echo.NewHTTPError(http.StatusConflict, "account already withdrawn")
		}
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to withdraw user")
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"message":          "ユーザーを退会処理しました（保持期間後に完全削除）",
		"id":               uint(id),
		"email":            user.Email,
		"retention_months": auth.WithdrawalRetentionMonths,
	})
}

// PurgeExpired POST /api/admin/users/purge-expired
// 保持期間を過ぎた退会ユーザーを物理削除する。
func (c *AdminUserController) PurgeExpired(ctx echo.Context) error {
	if c.deletion == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "user deletion is not configured")
	}
	n, err := c.deletion.PurgeExpiredWithdrawals(time.Time{})
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to purge expired withdrawals")
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"purged": n,
	})
}

func timeLayout() string {
	return "2006-01-02 15:04:05"
}
