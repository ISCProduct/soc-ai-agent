package routes

import (
	admincontrollers "Backend/internal/controllers/admin"
	applicationcontrollers "Backend/internal/controllers/application"
	insightcontrollers "Backend/internal/controllers/insight"
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/repositories"
	"Backend/internal/services/school"

	"github.com/labstack/echo/v4"
)

func SetupAdminRoutes(
	api *echo.Group,
	adminCompanyController *admincontrollers.AdminCompanyController,
	adminCrawlController *admincontrollers.AdminCrawlController,
	adminJobController *admincontrollers.AdminJobController,
	adminUserController *admincontrollers.AdminUserController,
	adminOrganizationController *admincontrollers.AdminOrganizationController,
	adminSchoolController *admincontrollers.AdminSchoolController,
	adminSchoolAppController *admincontrollers.AdminSchoolApplicationController,
	adminSchoolJobSuppressionController *admincontrollers.AdminSchoolJobSuppressionController,
	adminAuditController *admincontrollers.AdminAuditController,
	adminCompanyGraphController *admincontrollers.AdminCompanyGraphController,
	adminInterviewController *admincontrollers.AdminInterviewController,
	adminDashboardController *admincontrollers.AdminDashboardController,
	adminCostsController *admincontrollers.AdminCostsController,
	profileRecalcController *admincontrollers.AdminProfileRecalculationController,
	userScoreRecalculationController *admincontrollers.UserScoreRecalculationController,
	scoreValidationController *admincontrollers.AdminScoreValidationController,
	diagnosisQualityController *admincontrollers.AdminDiagnosisQualityController,
	collectiveInsightController *insightcontrollers.CollectiveInsightController,
	scraperSessionController *admincontrollers.AdminScraperSessionController,
	adminVectorController *admincontrollers.AdminVectorController,
	appController *applicationcontrollers.ApplicationController,
	teacherInsightController *insightcontrollers.TeacherStudentInsightController,
	teacherGuidanceController *insightcontrollers.TeacherGuidanceController,
	teacherESReviewController *insightcontrollers.TeacherESReviewController,
	userRepo *repositories.UserRepository,
	schoolService *school.SchoolService,
	adminSecret string,
	aiBudgetController *admincontrollers.AIBudgetController,
	growthController *usercontrollers.GrowthController,
) {
	admin := api.Group("/admin", EchoAdminAuth(userRepo, adminSecret))
	schoolScope := EchoAdminSchoolScope(schoolService)
	// システム管理者専用。担当校を持つ教員・学園側管理者は 403。
	platform := EchoRequirePlatformAdmin(schoolService)
	// is_admin 必須（職員=staff は不可）。権限管理・アカウント操作に使う。
	requireAdmin := EchoRequireAdmin()

	// ── 学校運営・教員向け（担当校スコープ）────────────────────────────
	admin.GET("/me/school-access", adminSchoolController.MySchoolAccess)

	admin.GET("/users", adminUserController.List, schoolScope)
	admin.PUT("/users/:id", adminUserController.Update, requireAdmin)
	admin.DELETE("/users/:id", adminUserController.Delete, requireAdmin)
	admin.GET("/teacher/students/tendency-analysis", teacherInsightController.TendencyAnalysis, schoolScope)
	// 単一生徒ルートは school_id クエリを持たないため schoolScope を掛けず、
	// コントローラで対象生徒の学校に対して EnsureAdminSchoolAccess を行う。
	admin.POST("/teacher/students/:id/guidances", teacherGuidanceController.Create)
	// ES添削の履歴（#1531）。担当校スコープを通し、学園一致はクエリ側で担保する。
	admin.GET("/teacher/students/:id/es-reviews", teacherESReviewController.List, schoolScope)
	// 学生のスコアと診断フェーズの履歴（SOCAIAGENT-601）。担当校の学生だけ。
	admin.GET("/students/:id/growth-history", growthController.ForStaff, schoolScope)

	admin.GET("/interviews", adminInterviewController.ListSessions, schoolScope)
	admin.GET("/interviews/:id/shadow-score", adminInterviewController.ShadowScore)
	admin.GET("/interviews/:id/videos", adminInterviewController.ListVideos)
	admin.GET("/interviews/videos/:video_id/url", adminInterviewController.VideoURL)

	admin.GET("/dashboard/users", adminDashboardController.ListUsers, schoolScope)
	admin.GET("/dashboard/users/:id", adminDashboardController.UserSessions)
	admin.GET("/dashboard/export/csv", adminDashboardController.ExportCSV, schoolScope)
	// 機能横断のコンバージョンファネル（#2039）。担当校以外は数えない
	admin.GET("/dashboard/funnel", adminDashboardController.Funnel, schoolScope)

	admin.GET("/applications", appController.AdminList, schoolScope)
	admin.PATCH("/applications/:id/status", appController.AdminUpdateStatus)

	admin.GET("/graduate-employments", adminJobController.GraduateEmployments, schoolScope)
	admin.GET("/graduate-employments/summary", adminJobController.GraduateEmploymentSummary, schoolScope)
	admin.POST("/graduate-employments", adminJobController.CreateGraduateEmployment)
	admin.GET("/graduate-employments/:id", adminJobController.GetGraduateEmployment)
	admin.PUT("/graduate-employments/:id", adminJobController.UpdateGraduateEmployment)

	// 学校メンバー・企業承認は担当校の運営業務
	admin.GET("/schools/:id", adminSchoolController.Get)
	// 面接動画の保持期間（SOCAIAGENT-671）。学校管理者のみ。職員は変更できない。
	admin.PUT("/schools/:id/interview-video-retention", adminSchoolController.UpdateInterviewVideoRetention, requireAdmin)
	admin.POST("/schools/:id/members", adminSchoolController.AddMember, requireAdmin)
	admin.DELETE("/schools/:id/members/:user_id", adminSchoolController.RemoveMember, requireAdmin)
	admin.GET("/schools/:id/company-approvals", adminSchoolController.ListCompanyApprovals)
	admin.POST("/schools/:id/company-approvals", adminSchoolController.AddCompanyApproval)
	admin.DELETE("/schools/:id/company-approvals/:company_id", adminSchoolController.RemoveCompanyApproval)

	// 掲載申請の審査キュー (#1507)。担当校のキャリア担当が承認・却下する。
	admin.GET("/schools/:id/company-applications", adminSchoolAppController.List)
	admin.POST("/schools/:id/company-applications/:appId/approve", adminSchoolAppController.Approve)
	admin.POST("/schools/:id/company-applications/:appId/reject", adminSchoolAppController.Reject)

	// 個別求人停止 (#1508)。企業承認は企業単位だが、問題のある求人だけを学校向けに止める。
	admin.GET("/schools/:id/job-suppressions", adminSchoolJobSuppressionController.List)
	admin.POST("/schools/:id/job-suppressions", adminSchoolJobSuppressionController.Create)
	admin.DELETE("/schools/:id/job-suppressions/:jobId", adminSchoolJobSuppressionController.Delete)

	// 企業・求人カタログの閲覧（掲載承認のため全件閲覧は担当校管理者にも必要）。
	// 企業マスタと面接質問は全校共有のため、書き込みはシステム管理者専用（SOCAIAGENT-692）。
	admin.GET("/companies", adminCompanyController.List)
	admin.GET("/companies/industries", adminCompanyController.Industries)
	admin.GET("/companies/names", adminCompanyController.Names)
	admin.GET("/companies/:id", adminCompanyController.Get)
	admin.PUT("/companies/:id", adminCompanyController.Update, platform)
	// 掲載公開・非公開は全テナント共通の DataStatus / IsActive を書き換えるのでシステム管理者専用。
	// 担当校ごとの掲載可否は /schools/:id/company-approvals で扱う。
	admin.PATCH("/companies/:id/publish", adminCompanyController.Publish, platform)
	admin.PATCH("/companies/:id/verify", adminCompanyController.Verify, platform)
	admin.PATCH("/companies/:id/reject", adminCompanyController.Reject, platform)
	// 企業情報の「取得」「確定」ボタンは職員にも開ける（オーナー決定 2026-11-22、SOCAIAGENT-692）。
	// 企業マスタは学校に属さないため担当校スコープは掛からない。費用は Search の月次予算と
	// singleflight（取得側の fetcher に配線済み）で全体として抑える。
	admin.POST("/companies/:id/fetch-tech-stack", adminCompanyController.FetchTechStack)
	admin.POST("/companies/:id/fetch-info", adminCompanyController.FetchCompanyInfo)
	admin.POST("/companies/:id/confirm-info", adminCompanyController.ConfirmCompanyInfo)
	// 面接練習で面接傾向を出せなかった企業（管理者が企業情報を取りに行くための一覧）
	admin.GET("/interview-hint-gaps", adminCompanyController.ListInterviewHintGaps, platform)
	admin.PATCH("/interview-hint-gaps/:id/resolve", adminCompanyController.ResolveInterviewHintGap, platform)
	admin.GET("/companies/:id/relation-graph", adminCompanyGraphController.RelationGraph)
	// 事業タグ（SOCAIAGENT-717）。タグ一覧は全校共有のため、書き込みはシステム管理者専用。
	admin.GET("/business-tags", adminCompanyController.ListBusinessTags)
	admin.GET("/companies/:id/business-tags", adminCompanyController.GetCompanyBusinessTags)
	admin.PUT("/companies/:id/business-tags", adminCompanyController.UpdateCompanyBusinessTags, platform)
	admin.GET("/companies/:id/interview-questions", adminInterviewController.ListCompanyQuestions)
	admin.POST("/companies/:id/interview-questions", adminInterviewController.CreateCompanyQuestion, platform)
	admin.POST("/companies/:id/interview-questions/generate", adminInterviewController.GenerateCompanyQuestions, platform)
	admin.PUT("/companies/:id/interview-questions/:qid", adminInterviewController.UpdateCompanyQuestion, platform)
	admin.DELETE("/companies/:id/interview-questions/:qid", adminInterviewController.DeleteCompanyQuestion, platform)
	admin.GET("/job-categories", adminJobController.JobCategories)
	admin.GET("/job-positions", adminJobController.JobPositions)
	// 求人は全校共有のデータなので、作成も公開・却下と同じくシステム管理者専用にする（SOCAIAGENT-956）。
	admin.POST("/job-positions", adminJobController.CreateJobPosition, platform)
	// 求人の公開・却下も企業と同じく全テナント共通の DataStatus / IsActive を書き換える。
	// 未公開企業の求人を公開できてしまうため、企業側と揃えてシステム管理者専用にする。
	// Any だと GET/HEAD/TRACE/PROPFIND まで同じハンドラに入る。ハンドラは
	// HTTP メソッドを見ず :action だけで publish / reject を分岐するので、
	// GET で公開・却下が実行できてしまう（状態変更を GET に載せない）。
	// 呼び出し元(FE・BFF・テスト)は全て PATCH で、ハンドラのコメントも PATCH
	// と書いてあるため、PATCH に絞る。
	admin.PATCH("/job-positions/:id/:action", adminJobController.JobPositionAction, platform)

	// ── システム管理者専用（テナント横断・インフラ）────────────────────
	admin.POST("/users/purge-expired", adminUserController.PurgeExpired, platform)

	admin.GET("/organizations", adminOrganizationController.List, platform)
	admin.POST("/organizations", adminOrganizationController.Create, platform)
	admin.GET("/organizations/:id", adminOrganizationController.Get, platform)
	admin.PUT("/organizations/:id", adminOrganizationController.Update, platform)
	admin.GET("/organizations/:id/members", adminOrganizationController.ListMembers, platform)
	admin.POST("/organizations/:id/members", adminOrganizationController.AddMember, platform)
	admin.PUT("/organizations/:id/members/:user_id", adminOrganizationController.UpdateMember, platform)
	admin.DELETE("/organizations/:id/members/:user_id", adminOrganizationController.RemoveMember, platform)

	admin.GET("/schools", adminSchoolController.List, platform)
	admin.POST("/schools", adminSchoolController.Create, platform)
	// 名前の変更（SOCAIAGENT-984）。GET /schools/:id と違い担当校の管理者・職員は通さない。
	admin.PUT("/schools/:id", adminSchoolController.Update, platform)

	admin.GET("/audit-logs", adminAuditController.List, platform)

	// コスト管理
	admin.GET("/costs/summary", adminCostsController.Summary, platform)
	admin.GET("/costs/breakdown", adminCostsController.Breakdown, platform)
	admin.GET("/costs/daily", adminCostsController.Daily, platform)
	admin.GET("/costs/monthly", adminCostsController.Monthly, platform)
	if aiBudgetController != nil {
		admin.GET("/ai-budgets", aiBudgetController.List, platform)
		admin.PUT("/ai-budgets", aiBudgetController.Set, platform)
		admin.DELETE("/ai-budgets/:scope/:scope_id", aiBudgetController.Delete, platform)
	}

	admin.POST("/profile-recalculation", profileRecalcController.RecalculateAll, platform)
	admin.POST("/profile-recalculation/:id", profileRecalcController.RecalculateOne, platform)
	admin.POST("/profile-recalculation/:id/rollback", profileRecalcController.Rollback, platform)
	admin.GET("/profile-recalculation/history", profileRecalcController.GetHistory, platform)

	admin.GET("/user-score-recalculation/preview", userScoreRecalculationController.Preview, platform)
	admin.POST("/user-score-recalculation/jobs", userScoreRecalculationController.Start, platform)
	admin.GET("/user-score-recalculation/jobs/:job_id", userScoreRecalculationController.GetJob, platform)
	admin.POST("/user-score-recalculation/jobs/:job_id/run", userScoreRecalculationController.RunBatch, platform)
	admin.POST("/user-score-recalculation/jobs/:job_id/pause", userScoreRecalculationController.Pause, platform)
	admin.POST("/user-score-recalculation/jobs/:job_id/resume", userScoreRecalculationController.Resume, platform)
	admin.POST("/user-score-recalculation/jobs/:job_id/cancel", userScoreRecalculationController.Cancel, platform)
	admin.POST("/user-score-recalculation/jobs/:job_id/rollback", userScoreRecalculationController.Rollback, platform)
	admin.POST("/user-score-recalculation/dry-run", userScoreRecalculationController.DryRun, platform)

	admin.GET("/score-validation/correlation", scoreValidationController.GetCorrelation, platform)
	admin.GET("/score-validation/phase-metrics", scoreValidationController.GetPhaseMetrics, platform)
	admin.GET("/score-validation/calibration", scoreValidationController.GetCalibration, platform)
	admin.POST("/score-validation/calibration/run", scoreValidationController.RunCalibration, platform)
	admin.GET("/score-validation/calibration/history", scoreValidationController.GetCalibrationHistory, platform)
	admin.GET("/score-validation/variants", scoreValidationController.ListVariants, platform)
	admin.POST("/score-validation/variants", scoreValidationController.CreateVariant, platform)
	admin.GET("/score-validation/variants/results", scoreValidationController.GetVariantResults, platform)
	admin.GET("/diagnosis-quality", diagnosisQualityController.List, platform)

	admin.POST("/collective-insights/rebuild-summaries", collectiveInsightController.RebuildSummaries, platform)

	admin.GET("/scraper-sessions", scraperSessionController.List, platform)
	admin.POST("/scraper-sessions", scraperSessionController.Upsert, platform)
	admin.DELETE("/scraper-sessions/:site_key", scraperSessionController.Delete, platform)

	admin.GET("/vector/status", adminVectorController.Status, platform)
	admin.POST("/vector/reembed", adminVectorController.Reembed, platform)
	admin.POST("/vector/company-research/reindex", adminVectorController.ReindexCompanyResearch, platform)

	admin.GET("/crawl-sources", adminCrawlController.ListSources, platform)
	admin.POST("/crawl-sources", adminCrawlController.CreateSource, platform)
	admin.PUT("/crawl-sources/:id", adminCrawlController.UpdateSource, platform)
	admin.POST("/crawl-sources/:id/run", adminCrawlController.RunSource, platform)
	admin.GET("/crawl-runs", adminCrawlController.Runs, platform)

	// /admin 配下に認証なしのグループを作らない(#1411)。年度計算だけを返す軽い
	// エンドポイントだが、認証の外にあると「/admin に生やせば守られる」前提が崩れ、
	// 次にこのグループへ足したハンドラが無認証で公開される。
	admin.GET("/company-graph/target-year", adminCompanyGraphController.TargetYear)
	admin.POST("/company-graph/crawl", adminCompanyGraphController.Crawl, platform)
	admin.POST("/company-graph/enrich-relations", adminCompanyGraphController.EnrichRelations, platform)

	admin.POST("/companies", adminCompanyController.Create, platform)
	admin.GET("/companies/l1-coverage", adminCompanyController.GetL1Coverage, platform)
	admin.POST("/companies/warm-l1", adminCompanyController.WarmL1Catalog, platform)
	admin.POST("/companies/fetch-missing-batch", adminCompanyController.FetchMissingBatch, platform)
	admin.POST("/companies/seed-l1", adminCompanyController.SeedL1Catalog, platform)
	admin.POST("/companies/web-search", adminCompanyController.WebSearchCompanyInfo, platform)
	admin.POST("/companies/web-search-relations", adminCompanyController.WebSearchCompanyRelations, platform)
	admin.GET("/companies/:id/gbiz-search", adminCompanyController.SearchGBiz, platform)
	admin.GET("/companies/:id/corporate-number-candidates", adminCompanyController.CorporateNumberCandidates, platform)
	admin.POST("/companies/:id/gbiz-sync", adminCompanyController.SyncGBiz, platform)
	admin.POST("/companies/:id/fetch-relations", adminCompanyController.FetchCompanyRelations, platform)
	admin.POST("/companies/:id/confirm-relations", adminCompanyController.ConfirmCompanyRelations, platform)
	admin.POST("/companies/:id/fetch-jobs", adminCompanyController.FetchJobs, platform)
	admin.POST("/companies/:id/fetch-persona", adminCompanyController.FetchPersona, platform)
	admin.POST("/companies/:id/fetch-all", adminCompanyController.FetchAllMissing, platform)
	admin.POST("/companies/:id/fetch-primary", adminCompanyController.FetchPrimary, platform)
}
