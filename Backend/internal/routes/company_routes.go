package routes

import (
	"net/http"

	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/middleware"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
)

// SetupCompanyRoutes 企業関連のルーティング設定
func SetupCompanyRoutes(api *echo.Group, relationController *companycontrollers.CompanyRelationController, userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver, budget AIBudgetGuards) {
	companies := api.Group("/companies")
	companies.GET("", relationController.GetCompanies)
	companies.GET("/correlation-options", relationController.GetCorrelationCompanies)
	companies.GET("/relations", relationController.GetAllCompanyRelations)
	companies.GET("/market-info", relationController.GetAllMarketInfo)
	// OpenAI WebSearch を呼ぶ未認証経路。コスト濫用をレート制限で止める（#1154）。
	// ログイン中の利用者には予算も適用する。キャッシュで返せることがあるので判定は AI の直前まで遅らせる。
	optionalAuth := EchoOptionalUserAuth(userSecret, access, orgs)
	companies.GET("/web-search", relationController.WebSearchCompanies, echoGuestAIRateLimit(), optionalAuth, budget.Deferred)
	companies.GET("/brief", relationController.GetCompanyBrief)
	companies.POST("/interview-hints", relationController.GetInterviewHints, echoGuestAIRateLimit(), optionalAuth, budget.Deferred)
	// 面接傾向が出ないまま面接を始めた企業を管理画面に載せる。偽の名前で一覧を埋められないようログイン必須
	companies.POST("/interview-hints/missing", relationController.ReportInterviewHintGap, echoGuestAIRateLimit(), EchoUserAuth(userSecret, access, orgs))
	companies.POST("/validate", relationController.ValidateCompany, echoGuestAIRateLimit(), optionalAuth, budget.Deferred)
	// 固定パスを :id より先に登録してEchoが優先解決する（順序は不問だがドキュメント目的で明示）
	companies.GET("/:id", relationController.GetCompanyByID)
	companies.GET("/:id/job-positions", relationController.GetCompanyJobPositions)
	companies.GET("/:id/relations", relationController.GetCompanyRelations)
	companies.GET("/:id/market-info", relationController.GetCompanyMarketInfo)
	// 企業相関図（学生向け）。既存の関係・企業プロフィールを画面用に組み立てる。
	// 未認証で叩けるため、IP単位のレート制限で連打を止める（SOCAIAGENT-694）。
	companies.GET("/:id/correlation-map", relationController.GetCompanyCorrelationMap, echoCorrelationMapRateLimit())
	companies.GET("/:id/correlation-map/compare", relationController.CompareCompanyBusiness, echoCorrelationMapRateLimit())
}

// echoCorrelationMapRateLimit は企業相関図のIP単位レート制限ミドルウェア（SOCAIAGENT-694）。
func echoCorrelationMapRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !middleware.CorrelationMapRateLimiter.Allow(middleware.GetClientIP(c.Request())) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// SetupCompanyResearchRoutes 企業研究AIチャット（SOCAIAGENT-724）。ログイン必須。
// 外部の AI を呼ぶので AI 予算を適用する（材料が無いときは AI を呼ばないため Deferred）。
// 1日の質問回数の上限はサービス側で数える（COMPANY_RESEARCH_CHAT_DAILY_LIMIT）。
func SetupCompanyResearchRoutes(api *echo.Group, ctrl *companycontrollers.ResearchChatController, similarCtrl *companycontrollers.SimilarController, userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver, budget AIBudgetGuards) {
	api.POST("/companies/:id/research-chat", ctrl.Ask, EchoUserAuth(userSecret, access, orgs), budget.Deferred)
	api.GET("/companies/:id/similar", similarCtrl.Get, EchoUserAuth(userSecret, access, orgs))
}
