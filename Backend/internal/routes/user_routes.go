package routes

import (
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
)

// #985: entitlementsは組織ごとのプランを反映するため、EchoUserAuthで組織IDを解決してから渡す。
// /profileも以前は未認証でクエリのuser_idを信頼していたため、同様にEchoUserAuthを必須にする。
func SetupUserRoutes(api *echo.Group, profileController *usercontrollers.IntegratedProfileController, entitlementController *usercontrollers.EntitlementController, preferenceController *usercontrollers.UserPreferenceController, guidanceController *usercontrollers.StudentGuidanceController, scoutController *usercontrollers.StudentScoutController, userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver, aiBudgetController *usercontrollers.AIBudgetController, growthController *usercontrollers.GrowthController, videoRetentionController *usercontrollers.InterviewVideoRetentionController, schoolsController *usercontrollers.UserSchoolsController) {
	user := api.Group("/user", EchoUserAuth(userSecret, access, orgs))
	user.GET("/profile", profileController.GetProfile)
	if aiBudgetController != nil {
		user.GET("/ai-budget", aiBudgetController.Me)
	}
	// 学生本人の希望条件 (#1094)。企業向け学生検索のフィルタ軸になる。
	user.GET("/preferences", preferenceController.Get)
	user.PUT("/preferences", preferenceController.Put)
	user.GET("/industries", preferenceController.Industries)
	user.GET("/training-consent", preferenceController.GetTrainingConsent)
	// 本人の学校が選んだ面接動画の保持期間（SOCAIAGENT-671）。クエリの user_id は見ない。
	user.GET("/interview-video-retention", videoRetentionController.Get)
	// 本人の学園の有効な学校（プロフィールの学校の選択肢。SOCAIAGENT-988）。クエリの値は見ない。
	user.GET("/schools", schoolsController.List)
	user.PUT("/training-consent", preferenceController.PutTrainingConsent)
	// 本人のスコアと診断フェーズの履歴（SOCAIAGENT-601）。クエリの user_id は見ない。
	user.GET("/growth-history", growthController.ForStudent)
	// 教員からの軌道修正・提案案内
	user.GET("/guidances", guidanceController.List)
	user.POST("/guidances/:id/dismiss", guidanceController.Dismiss)
	// スカウト受信・辞退・ブロック (#1095)
	if scoutController != nil {
		user.GET("/scouts", scoutController.List)
		user.POST("/scouts/:id/view", scoutController.View)
		user.POST("/scouts/:id/accept", scoutController.Accept)
		user.POST("/scouts/:id/decline", scoutController.Decline)
		user.POST("/scout-blocks", scoutController.BlockCompany)
	}
	api.GET("/entitlements", entitlementController.GetEntitlements, EchoUserAuth(userSecret, access, orgs))
}
