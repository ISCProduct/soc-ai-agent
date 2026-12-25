package user

import (
	"Backend/internal/entitlement"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/organization"
	"net/http"

	"github.com/labstack/echo/v4"
)

// adminSchoolLister は管理者・職員の担当校を返す。担当校があれば、画面の機能の出し分けも管理 API と同じ判定にそろえる。
type adminSchoolLister interface {
	ListAdminSchools(userID uint) ([]models.School, error)
}

type EntitlementController struct {
	orgs    *organization.OrganizationService
	schools adminSchoolLister
}

// SetSchoolService は担当校の取得元を設定する（SOCAIAGENT-989）。
func (c *EntitlementController) SetSchoolService(s adminSchoolLister) {
	c.schools = s
}

func NewEntitlementController(orgs *organization.OrganizationService) *EntitlementController {
	return &EntitlementController{orgs: orgs}
}

// GetEntitlements GET /api/entitlements — 現行プランの機能フラグ（#810。契約は #612）
//
// #985: 以前はグローバル環境変数DEFAULT_PLANのみを見ており、組織ごとに設定された
// plan/contract_end_date(admin organizations API経由)が反映されなかった。
// リクエストコンテキストの組織ID(EchoUserAuth経由)から実際の契約プランを解決する。
// 組織IDが解決できない/組織取得に失敗した場合はfail-closed(PlanFree)にする。
// CurrentPlan()(DEFAULT_PLAN未設定時はPlanPro)へフォールバックすると、
// 一時的な組織取得失敗でFree/期限切れ組織にもPro機能を返してしまう。
func (c *EntitlementController) GetEntitlements(ctx echo.Context) error {
	plan := entitlement.PlanFree
	reqCtx := ctx.Request().Context()
	if orgID, ok := middleware.OrganizationIDFromContext(reqCtx); ok && c.orgs != nil {
		// 学校の契約があれば学校を優先し、学校が決まらない・取れないときは学園の契約（SOCAIAGENT-989）。
		// 利用者が分からないときも学園の契約。学園が取れなければ free のまま。
		userID, _ := middleware.UserIDFromContext(reqCtx)
		if p, err := c.orgs.UserPlan(reqCtx, orgID, userID); err == nil {
			plan = p
		}
		// 担当校のある先生・職員は、管理 API（CSV 出力など）と同じく担当校のうち最も高いプランで見せる。
		// 取得に失敗したときは free（管理 API 側も fail-closed なので、画面と実行の判定をそろえる）
		if c.schools != nil && userID != 0 {
			schools, err := c.schools.ListAdminSchools(userID)
			switch {
			case err != nil:
				plan = entitlement.PlanFree
			case len(schools) > 0:
				if org, err := c.orgs.Get(orgID); err == nil && org != nil {
					plan = organization.AdminPlan(org, schools)
				} else {
					plan = entitlement.PlanFree
				}
			}
		}
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"plan":     plan,
		"features": entitlement.FeaturesFor(plan),
	})
}
