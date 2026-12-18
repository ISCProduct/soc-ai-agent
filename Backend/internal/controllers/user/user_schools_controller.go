package user

import (
	"net/http"

	"Backend/internal/middleware"
	"Backend/internal/models"

	"github.com/labstack/echo/v4"
)

// userSchoolsLimit は学園の学校の上限。学園の学校は数校〜数十校なので、これで全件になる。
const userSchoolsLimit = 500

type schoolLister interface {
	List(organizationID *uint, limit, offset int) ([]models.School, int64, error)
}

// userSchool はプロフィールの学校の選択肢（名前と ID だけ）。
type userSchool struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// UserSchoolsController は、本人の学園の有効な学校を返す（SOCAIAGENT-988）。
// プロフィールの学校の選択肢に使う。学園は認証済みの利用者の学園だけで決め、クエリの値は見ない。
type UserSchoolsController struct {
	schools schoolLister
}

func NewUserSchoolsController(schools schoolLister) *UserSchoolsController {
	return &UserSchoolsController{schools: schools}
}

// List は GET /api/user/schools。
func (c *UserSchoolsController) List(ctx echo.Context) error {
	orgID, ok := middleware.OrganizationIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	schools, _, err := c.schools.List(&orgID, userSchoolsLimit, 0)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to load schools")
	}
	out := make([]userSchool, 0, len(schools))
	for _, s := range schools {
		if s.Status == models.SchoolStatusActive {
			out = append(out, userSchool{ID: s.ID, Name: s.Name})
		}
	}
	return ctx.JSON(http.StatusOK, map[string]any{"schools": out})
}
