package main

import (
	"Backend/internal/companyfetch"
	"Backend/internal/config"
	abilitycontrollers "Backend/internal/controllers/ability"
	admincontrollers "Backend/internal/controllers/admin"
	applicationcontrollers "Backend/internal/controllers/application"
	assessmentcontrollers "Backend/internal/controllers/assessment"
	authcontrollers "Backend/internal/controllers/auth"
	chatcontrollers "Backend/internal/controllers/chat"
	companycontrollers "Backend/internal/controllers/company"
	companysearchcontrollers "Backend/internal/controllers/companysearch"
	consultationcontrollers "Backend/internal/controllers/consultation"
	contactcontrollers "Backend/internal/controllers/contact"
	escontrollers "Backend/internal/controllers/es"
	githubcontrollers "Backend/internal/controllers/github"
	graduateoutcomecontrollers "Backend/internal/controllers/graduateoutcome"
	insightcontrollers "Backend/internal/controllers/insight"
	integrationcontrollers "Backend/internal/controllers/integration"
	interviewcontrollers "Backend/internal/controllers/interview"
	notificationcontrollers "Backend/internal/controllers/notification"
	portfoliocontrollers "Backend/internal/controllers/portfolio"
	releasecontrollers "Backend/internal/controllers/release"
	resumecontrollers "Backend/internal/controllers/resume"
	schedulecontrollers "Backend/internal/controllers/schedule"
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/infrastructure/redisx"
	"Backend/internal/logger"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/observability"
	"Backend/internal/openai"
	"Backend/internal/queue"
	"Backend/internal/ragclient"
	"Backend/internal/repositories"
	"Backend/internal/routes"
	"Backend/internal/safego"
	"Backend/internal/scraper"
	abilitysvc "Backend/internal/services/ability"
	"Backend/internal/services/admin"
	"Backend/internal/services/analysis"
	"Backend/internal/services/application"
	assessmentsvc "Backend/internal/services/assessment"
	"Backend/internal/services/auth"
	calendarsvc "Backend/internal/services/calendar"
	"Backend/internal/services/chat"
	"Backend/internal/services/company"
	"Backend/internal/services/companyauth"
	"Backend/internal/services/companyportal"
	contactsvc "Backend/internal/services/contact"
	"Backend/internal/services/costs"
	"Backend/internal/services/diagnosis"
	"Backend/internal/services/edinet"
	"Backend/internal/services/email"
	"Backend/internal/services/esreview"
	"Backend/internal/services/flywheel"
	"Backend/internal/services/gbizinfo"
	"Backend/internal/services/github"
	graduateoutcomesvc "Backend/internal/services/graduateoutcome"
	"Backend/internal/services/growth"
	"Backend/internal/services/houjinbangou"
	"Backend/internal/services/hr"
	integrationsvc "Backend/internal/services/integration"
	"Backend/internal/services/interview"
	"Backend/internal/services/interview/shadowscorer"
	"Backend/internal/services/matching"
	notificationsvc "Backend/internal/services/notification"
	"Backend/internal/services/oauth"
	"Backend/internal/services/organization"
	"Backend/internal/services/piimask"
	portfoliosvc "Backend/internal/services/portfolio"
	"Backend/internal/services/refreshtoken"
	"Backend/internal/services/release"
	"Backend/internal/services/resume"
	"Backend/internal/services/schedule"
	"Backend/internal/services/school"
	"Backend/internal/services/schoolapproval"
	"Backend/internal/services/shared"
	"Backend/internal/services/skillscore"
	"Backend/internal/services/storage"
	"Backend/internal/services/teacher"
	"Backend/internal/services/technology"
	"Backend/internal/services/tenantbinding"
	"Backend/internal/services/training"
	"Backend/internal/services/training/scorerexport"
	"Backend/internal/services/userpreference"
	"Backend/internal/services/videoretention"
	"Backend/internal/terms"
	"Backend/internal/usagectx"
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// wildcardPattern は "https://*.shukatsu-ai.jp" のようなオリジンパターンの前後を保持する。
type wildcardPattern struct {
	prefix string
	suffix string
}

func (p wildcardPattern) matches(origin string) bool {
	return len(origin) >= len(p.prefix)+len(p.suffix) &&
		strings.HasPrefix(origin, p.prefix) && strings.HasSuffix(origin, p.suffix)
}

func buildAllowedOrigins() (exact map[string]struct{}, wildcards []wildcardPattern) {
	exact = make(map[string]struct{})
	raw := os.Getenv("ALLOWED_ORIGINS")

	for _, origin := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(origin)
		if trimmed == "" {
			continue
		}
		// "https://*.shukatsu-ai.jp" のようなワイルドカードエントリは学園マルチテナント
		// サブドメイン(<学園slug>.shukatsu-ai.jp)やadmin.shukatsu-ai.jpからの直接アクセスを許可する。
		if idx := strings.IndexByte(trimmed, '*'); idx != -1 {
			wildcards = append(wildcards, wildcardPattern{prefix: trimmed[:idx], suffix: trimmed[idx+1:]})
			continue
		}
		exact[trimmed] = struct{}{}
	}

	// フェイルセーフ: ALLOWED_ORIGINS 未設定時は全オリジン拒否（#327）
	// ローカル開発時は .env に ALLOWED_ORIGINS=http://localhost:3000 を明示設定してください。
	if len(exact) == 0 && len(wildcards) == 0 {
		slog.Warn("ALLOWED_ORIGINS が未設定のため、全クロスオリジンリクエストを拒否します",
			"hint", "ローカル開発時は .env に ALLOWED_ORIGINS=http://localhost:3000 を設定してください")
	}

	return exact, wildcards
}

func isAllowedOrigin(origin string, exact map[string]struct{}, wildcards []wildcardPattern) bool {
	if _, ok := exact[origin]; ok {
		return true
	}
	for _, w := range wildcards {
		if w.matches(origin) {
			return true
		}
	}
	return false
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		if r.TLS != nil {
			w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// buildCORSMiddleware は許可オリジンを一度だけ構築してCORSミドルウェアを返す
func buildCORSMiddleware() func(http.Handler) http.Handler {
	exact, wildcards := buildAllowedOrigins()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			allowed := isAllowedOrigin(origin, exact, wildcards)

			w.Header().Add("Vary", "Origin")
			if allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				// credentials: 'include' 付きのフロント直叩き（Googleカレンダー OAuth など）に必要
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept, X-User-ID, X-User-Token, X-Admin-Email, X-Admin-Token, X-Company-User-ID, X-Company-User-Token")

			if r.Method == "OPTIONS" {
				if origin != "" && !allowed {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusOK)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// checkAnnotationFont はサーバー起動時に PDF アノテーション用フォントの存在を確認し、
// 設定に問題がある場合は警告ログを出力する。
// フォントが存在しない場合もサーバー起動は継続するが、PDF 注釈が劣化する旨を明示する。
func checkAnnotationFont() {
	fontPath := os.Getenv("ANNOTATION_FONT_PATH")
	if fontPath == "" {
		slog.Warn("ANNOTATION_FONT_PATH が設定されていません。フォールバックフォントを使用します",
			"hint", "環境変数 ANNOTATION_FONT_PATH にフォントパスを設定してください")
		return
	}
	if _, err := os.Stat(fontPath); os.IsNotExist(err) {
		slog.Warn("ANNOTATION_FONT_PATH のフォントが見つかりません",
			"path", fontPath,
			"hint", "Dockerfileで fonts-noto-cjk がインストールされているか確認してください")
		return
	}
	slog.Info("PDF アノテーションフォント確認済み", "path", fontPath)
}

func main() {
	// 構造化ログの初期化（LOG_LEVEL / LOG_FORMAT 環境変数で制御）
	logger.Setup()
	middleware.UseRequestIDLogger()

	flushSentry, sentryOn := observability.InitSentry()
	defer flushSentry()

	cfg, db, aiClient, oauthConfig := bootstrap()

	// ── インフラ層: リポジトリ (domain/repository インターフェースを実装) ──────────
	// ユーザー・認証
	userRepo := repositories.NewUserRepository(db)
	pendingRegistrationRepo := repositories.NewPendingRegistrationRepository(db)
	// チャット・分析
	questionWeightRepo := repositories.NewQuestionWeightRepository(db)
	chatMessageRepo := repositories.NewChatMessageRepository(db)
	userWeightScoreRepo := repositories.NewUserWeightScoreRepository(db)
	growthSnapshots := repositories.NewUserGrowthSnapshotRepository(db)
	growthRecorder := growth.NewSnapshotter(growthSnapshots)
	aiGeneratedQuestionRepo := repositories.NewAIGeneratedQuestionRepository(db)
	predefinedQuestionRepo := repositories.NewPredefinedQuestionRepository(db)
	phaseRepo := repositories.NewAnalysisPhaseRepository(db)
	progressRepo := repositories.NewUserAnalysisProgressRepository(db)
	sessionValidationRepo := repositories.NewSessionValidationRepository(db)
	conversationContextRepo := repositories.NewConversationContextRepository(db)
	// 職種・企業
	jobCategoryRepo := repositories.NewJobCategoryRepository(db)
	companyRepo := repositories.NewCompanyRepository(db)
	crawlRepo := repositories.NewCrawlRepository(db)
	popularityRepo := repositories.NewCompanyPopularityRepository(db)
	scraperSessionRepo := repositories.NewScraperSessionRepository(db)
	graduateRepo := repositories.NewGraduateEmploymentRepository(db)
	companyRelationRepo := repositories.NewCompanyRelationRepository(db)
	companyQueryRepo := repositories.NewCompanyQueryRepository(db)
	// 学生・無認証向けの企業参照は審査前のゲスト投稿を隠す（#1203）
	companyPublicRepo := repositories.NewCompanyPublicRepository(db)
	matchRepo := repositories.NewUserCompanyMatchRepository(db)
	profileRecalcRepo := repositories.NewProfileRecalculationRepository(db)
	// 埋め込み・マッチング
	userEmbeddingRepo := repositories.NewUserEmbeddingRepository(db)
	jobEmbeddingRepo := repositories.NewJobCategoryEmbeddingRepository(db)
	// 面接
	interviewSessionRepo := repositories.NewInterviewSessionRepository(db)
	interviewUtteranceRepo := repositories.NewInterviewUtteranceRepository(db)
	interviewReportRepo := repositories.NewInterviewReportRepository(db)
	videoRepo := repositories.NewInterviewVideoRepository(db)
	interviewCompanyQuestionRepo := repositories.NewInterviewCompanyQuestionRepository(db)
	interviewQuestionStateRepo := repositories.NewInterviewQuestionStateRepository(db)
	// その他
	resumeRepo := repositories.NewResumeRepository(db)
	auditLogRepo := repositories.NewAuditLogRepository(db)
	// GitHub連携
	githubRepo := repositories.NewGitHubRepository(db)
	skillScoreRepo := repositories.NewSkillScoreRepository(db)
	// 応募・選考ステータス
	appStatusRepo := repositories.NewUserApplicationStatusRepository(db)
	// 管理者・企業所有者の判定(応募管理・学生分析・面接の企業ブリーフが使う)
	companyAccessRepo := repositories.NewCompanyAccessRepository(db)
	// APIコストモニタリング
	apiCallLogRepo := repositories.NewAPICallLogRepository(db)
	aiBudgetRepo := repositories.NewAIBudgetRepository(db)
	aiBudgetService := costs.NewAIBudgetService(aiBudgetRepo)
	realtimeUsageRepo := repositories.NewRealtimeUsageRepository(db)

	// サービス層の初期化
	emailService := email.NewEmailService()

	// Redis（#617）: レート制限共有 + 永続ジョブキュー。未設定時はインメモリ/go func フォールバック。
	rdb := redisx.NewFromEnv()
	if rdb != nil {
		// 全てのIP/利用者単位の制限器を共有Redisへ（複数タスクでも上限が二重にならない）
		middleware.UseRedisRateLimiters(rdb)
	}
	// 月次の費用アラートの「今月は通知済み」も共有 Redis で見る（タスク・デプロイをまたいで月1回。SOCAIAGENT-965）
	costs.UseRedisForAlerts(rdb)
	var jobEnqueuer shared.JobEnqueuer
	var queueServer *queue.Server
	var qClient *queue.Client
	if rdb != nil {
		qClient = queue.NewClient(rdb)
		jobEnqueuer = &queue.EnqueuerAdapter{Client: qClient}
	}

	apiCostService := costs.NewAPICostService(apiCallLogRepo)
	realtimeUsageService := costs.NewRealtimeUsageService(realtimeUsageRepo, emailService)
	companySearchBudget := costs.NewCompanySearchBudgetService(apiCallLogRepo, emailService)
	companySearchFlight := company.NewCompanySearchFlight()
	// OpenAI APIコール時にトークン使用量をロギング
	aiClient.OnUsage = func(u openai.Usage) {
		apiCostService.LogUsage(u)
	}
	// ローカル推論先の障害時に OpenAI へ無条件でフォールバックすると、障害が続く間
	// 全トラフィックが従量課金へ移る。日次/月次のUSD上限と分間レートで打ち切る(#1293)
	aiClient.SetFallbackGuard(costs.NewOpenAIFallbackGuard(apiCallLogRepo))
	schoolRepo := repositories.NewSchoolRepository(db)
	schoolService := school.NewSchoolService(schoolRepo, userRepo)
	authService := auth.NewAuthService(userRepo, pendingRegistrationRepo, emailService)
	authService.SetSchoolRepo(schoolRepo)
	if jobEnqueuer != nil {
		authService.SetJobEnqueuer(jobEnqueuer)
	}
	// リフレッシュトークン管理 (#616)
	refreshTokenRepo := repositories.NewUserRefreshTokenRepository(db)
	refreshTokenService := refreshtoken.NewRefreshTokenService(refreshTokenRepo)
	authService.SetRefreshTokenService(refreshTokenService)
	authService.SetResendLimiter(middleware.VerificationResendEmailRateLimiter)
	skillScoreService := skillscore.NewSkillScoreService(skillScoreRepo)
	githubService := github.NewGitHubService(githubRepo, skillScoreService, aiClient)
	termsPolicy := terms.FromEnvironment()
	oauthService := oauth.NewOAuthService(userRepo, oauthConfig, githubService, termsPolicy)
	oauthService.SetRefreshTokenService(refreshTokenService)
	chatService := chat.NewChatService(aiClient, questionWeightRepo, chatMessageRepo, userWeightScoreRepo, aiGeneratedQuestionRepo, predefinedQuestionRepo, jobCategoryRepo, userRepo, userEmbeddingRepo, jobEmbeddingRepo, phaseRepo, progressRepo, sessionValidationRepo, conversationContextRepo)
	chatService.SetGrowthRecorder(growthRecorder)
	// 本人の希望（分野・勤務地）を聞き取る（SOCAIAGENT-850。MATCHING_PREFERENCE_TIER=off で聞かない）
	chatService.SetPreferenceStore(repositories.NewChatSessionPreferenceRepository(db))
	matchingService := matching.NewMatchingService(userWeightScoreRepo, companyRepo, matchRepo, aiClient)
	resumeService := resume.NewResumeService(resumeRepo, "storage/resumes", aiClient)
	// 履歴書を外部の LLM へ送る前の伏字の辞書に、その学生の氏名・メール・学校名を使う。読めないときは送らない
	subjectReader := piimask.SubjectReaderFunc(func(userID uint) (piimask.Subject, error) {
		u, err := userRepo.GetUserByID(userID)
		if err != nil {
			return piimask.Subject{}, err
		}
		return piimask.Subject{Name: u.Name, Email: u.Email, SchoolName: u.SchoolName}, nil
	})
	resumeService.SetSubjectReader(subjectReader)
	githubService.SetSubjectReader(subjectReader) // GitHub 要約の README も、外の LLM へ送る前に同じ辞書で伏字にする
	escontrollers.SetSubjectReader(subjectReader) // ES 添削・リライトも、外の LLM へ送る前に同じ辞書で伏字にする
	crawlService := company.NewCrawlService(crawlRepo, companyRepo, popularityRepo, aiClient)
	gbizInfoRepo := repositories.NewGBizInfoRepository(db)
	gbizInfoService := gbizinfo.NewGBizInfoService(cfg, gbizInfoRepo, companyRepo, companyRelationRepo)
	infoFetcher := company.NewCompanyInfoFetcher(companyRepo, aiClient, gbizInfoService)
	infoFetcher.SetSearchBudget(companySearchBudget)
	infoFetcher.SetSearchFlight(companySearchFlight)
	// web_search は検索結果が固定8,000トークン/callで課金される。info/relations/tech が
	// 別々に検索すると1社あたり3回分かかるため、検索結果を共有して1回に寄せる(#1124)。
	companySharedSearch := company.NewSearchContext()
	infoFetcher.SetSharedSearch(companySharedSearch)
	// 関連企業として新規作成された会社(gbizinfo経由/AI検索経由の両方)にも
	// infoFetcherで詳細情報を充填する(空データの企業が量産される問題への対応)。
	gbizInfoService.SetDetailFetcher(infoFetcher)
	// gBizINFO は法人番号が無いと何も引けない。商号しか分かっていない企業のために、
	// 国税庁 法人番号システムで法人番号を特定できるようにする(未設定なら無効)。
	houjinBangouClient := houjinbangou.NewClientFromEnv()
	gbizInfoService.SetCorporateNumberFinder(houjinBangouClient)
	infoFetcher.SetHoujinAddressFinder(houjinBangouClient) // gBiz に所在地が無い企業を法人番号APIで補う(#825)
	relationsFetcher := company.NewCompanyRelationsFetcher(companyRepo, companyRelationRepo, aiClient, gbizInfoService)
	relationsFetcher.SetSearchBudget(companySearchBudget)
	relationsFetcher.SetSearchFlight(companySearchFlight)
	relationsFetcher.SetSharedSearch(companySharedSearch)
	relationsFetcher.SetInfoFetcher(infoFetcher)
	jobFetcher := company.NewJobFetchService(companyRepo, aiClient)
	jobFetcher.SetSearchBudget(companySearchBudget)
	jobFetcher.SetSearchFlight(companySearchFlight)
	crawlService.SetInfoFetcher(infoFetcher)
	crawlService.SetJobFetcher(jobFetcher)
	crawlService.SetCorporateNumberFinder(houjinBangouClient)
	crawlService.SetRegistryFinder(houjinBangouClient) // 登記照合の日次ジョブ（SOCAIAGENT-617）
	// IR・プレスリリースからの資本関係の取り込み（SOCAIAGENT-1002。相手の特定に上の法人番号APIを使う）
	crawlService.SetIRCapitalStore(companyRelationRepo)
	companyResearchRepo := repositories.NewCompanyResearchRepository(db)
	researchRAG := ragclient.NewResearchClient(config.RAGReviewURL())
	crawlService.SetEDINETIngest(edinet.NewClient(cfg.EDINETBaseURL, cfg.EDINETAPIKey), companyResearchRepo)
	crawlService.SetEDINETRelationStore(companyRelationRepo) // 有報の関係会社の状況（SOCAIAGENT-1001）
	crawlService.SetResearchIndexer(researchRAG)
	// 企業クロールのバッチの費用の上限（CRAWL_BATCH_MAX_COST_USD。既定は上限なし）の集計元（SOCAIAGENT-656）
	crawlService.SetBatchCostReader(apiCallLogRepo)
	auditLogService := admin.NewAuditLogService(auditLogRepo)
	analysisService := analysis.NewAnalysisScoringService(
		userWeightScoreRepo,
		chatMessageRepo,
		progressRepo,
		conversationContextRepo,
		userEmbeddingRepo,
		jobEmbeddingRepo,
		matchRepo,
		aiClient,
		nil,
	)
	interviewService := interview.NewInterviewService(interviewSessionRepo, interviewUtteranceRepo, interviewReportRepo, userRepo, emailService, aiClient, realtimeUsageService)
	// 保存先は採点フラグと別に置く。フラグを切ったあとも、保存済みの結果を管理者が読めるようにする。
	shadowStore := repositories.NewInterviewShadowScoreRepository(db)
	interviewService.SetShadowStore(shadowStore)
	interviewService.SetShadowMask(scorerexport.NewInterviewShadowMask(userRepo, repositories.NewTrainingScorerExportRepository(db)).ForUser)
	if scorer, err := shadowscorer.LoadFromEnv(interview.RubricKeys(), interview.RubricScoreMin, interview.RubricScoreMax); err != nil {
		log.Printf("シャドー採点を有効にできません: %v", err)
	} else if scorer != nil {
		interviewService.SetShadowScorer(scorer, shadowStore)
	}
	// 面接1回ごとに STT / LLM / TTS を叩くため、セッション数がそのまま費用に効く。
	// 既定は監視のみで、止めるのは INTERVIEW_BUDGET_ENFORCE を明示したときだけ。
	interviewService.SetBudgetGuard(costs.NewInterviewBudgetService(interviewSessionRepo, costs.NotifyInterviewBudgetToDiscord))
	if jobEnqueuer != nil {
		interviewService.SetJobEnqueuer(jobEnqueuer)
	}
	interviewService.StartWorker()

	diagnosisQualityRepo := repositories.NewDiagnosisQualityRepository(db)
	diagnosisQualityService := diagnosis.NewQualityService(
		diagnosisQualityRepo,
		userWeightScoreRepo,
		chatMessageRepo,
		matchRepo,
		aiClient,
	)
	diagnosisQualityService.SetSubjectReader(subjectReader) // 会話の抜粋を外の LLM へ送る前に、同じ辞書で伏字にする

	if rdb != nil {
		queueServer = queue.NewServer(rdb)
		// 学生向けメールは、ジョブの ID とトークンから宛先を DB で引き直して送る（SOCAIAGENT-969）。
		// 品質評価（SOCAIAGENT-974）。再マッチングと同じく、費用の配賦先と予算判定を載せた context で呼ぶ。
		queueServer.RegisterHandlers(auth.NewUserEmailDelivery(userRepo, pendingRegistrationRepo, emailService), interviewService, diagnosis.NewWorkerRunner(diagnosisQualityService, aiBudgetService))
		// 再マッチング（SOCAIAGENT-824）。直接実行と同じく、費用の配賦先と予算判定を載せた context で呼ぶ。
		queueServer.RegisterMatchingHandler(queue.MatchingRecalculatorFunc(
			func(ctx context.Context, userID, orgID uint, sessionID string) error {
				ctx = usagectx.WithActor(ctx, userID, orgID)
				ctx = costs.WithUserAIBudgetCheck(ctx, aiBudgetService, userID)
				return matchingService.CalculateMatching(ctx, userID, sessionID)
			}), qClient)
		// ワーカーの起動は企業向けメールのハンドラ登録（スカウトの初期化後）まで待つ。
	}

	// クロス機能連携サービス（チャットスコア↔面接/職務経歴書レビュー）
	crossFeatureService := flywheel.NewCrossFeatureIntegrationService(userWeightScoreRepo)
	crossFeatureService.SetGrowthRecorder(growthRecorder)
	interviewService.SetCrossFeatureService(crossFeatureService)
	// 面接の全体同時数の上限（SOCAIAGENT-823）。0 以下で無制限。Redis があれば複数タスクで共有する。
	interviewCapacityGate := interview.NewCapacityGate(rdb,
		int64(shared.GetIntEnv("INTERVIEW_MAX_CONCURRENT_SESSIONS", 30)),
		interview.SlotTTLMinutes(shared.GetIntEnv("INTERVIEW_SLOT_TTL_MINUTES", 45)))
	// 学校（組織）単位の上限。1 校が全体枠を食い尽くさないための設定。0 以下は学校単位では制限しない。
	interviewCapacityGate.SetOrgLimit(int64(shared.GetIntEnv("INTERVIEW_MAX_CONCURRENT_SESSIONS_PER_ORG", 0)))
	interviewService.SetCapacityGate(interviewCapacityGate)
	interviewService.SetMatchingRunner(matchingService)
	interviewService.SetAIBudget(aiBudgetService)
	interviewService.SetCompanyQuestionRepo(interviewCompanyQuestionRepo)
	interviewService.SetQuestionStateRepo(interviewQuestionStateRepo)
	interviewService.SetResearchRepo(repositories.NewInterviewResearchRepository(db))
	interviewService.SetSkillScoreRepo(skillScoreRepo)
	interviewService.SetCompanyRepo(companyPublicRepo)
	interviewService.SetSchoolAccess(schoolService)
	interviewService.SetResumeTextReader(resumeRepo)
	interviewService.SetCompanyOwnerChecker(func(userID, companyID uint) (bool, error) {
		return shared.UserOwnsCompany(companyAccessRepo, userID, companyID)
	})
	resumeService.SetCrossFeatureService(crossFeatureService)
	resumeService.SetMatchingRunner(matchingService)
	if jobEnqueuer != nil {
		resumeService.SetJobEnqueuer(jobEnqueuer)
	}
	resumeService.SetAIBudget(aiBudgetService)

	// コントローラー層の初期化
	organizationRepo := repositories.NewOrganizationRepository(db)
	organizationService := organization.NewOrganizationService(organizationRepo)
	// ログイン・新規登録・メール認証完了で、メールのドメインから学園に結び付ける（SOCAIAGENT-988）
	tenantBinder := tenantbinding.NewBinder(organizationService, schoolRepo)
	authService.SetTenantBinder(tenantBinder)
	oauthService.SetTenantBinder(tenantBinder)
	// ルートでのログインを学園のサブドメインへ受け渡すコードも、OAuth と同じ保管先に置く（SOCAIAGENT-988）
	oauthCodes := auth.NewOAuthCodeStore(rdb)
	authController := authcontrollers.NewAuthController(authService, cfg.UserSecret, termsPolicy)
	authController.SetOAuthCodeStore(oauthCodes)
	oauthController := authcontrollers.NewOAuthController(oauthService, organizationService, oauthCodes)
	chatController := chatcontrollers.NewChatController(chatService, matchingService, analysisService, userRepo, emailService)
	// 推薦への「合う／合わない」（SOCAIAGENT-670）
	chatController.SetMatchFeedback(matching.NewMatchFeedbackService(repositories.NewUserMatchFeedbackRepository(db)))
	chatController.SetAIBudget(aiBudgetService)
	if jobEnqueuer != nil {
		chatController.SetJobEnqueuer(jobEnqueuer)
	}
	chatController.SetDiagnosisQualityService(diagnosisQualityService)
	// チャット後のマッチングはキューのワーカーで動く（SOCAIAGENT-954）。使い切った失敗は、直接実行のときと同じくメールで知らせる。
	queueServer.SetMatchingFailureNotifier(chatController.NotifyMatchingFailure)
	relationController := companycontrollers.NewCompanyRelationController(companyQueryRepo, aiClient)
	relationController.SetInterviewHintsService(company.NewInterviewHintsService(companyQueryRepo, aiClient))
	businessTagRepo := repositories.NewCompanyBusinessTagRepository(db)
	correlationMapService := company.NewCompanyCorrelationMapService(companyRepo, companyRelationRepo)
	correlationMapService.SetBusinessTagRepository(businessTagRepo)
	relationController.SetCorrelationMapService(correlationMapService)
	interviewHintGapRepo := repositories.NewInterviewHintGapRepository(db)
	relationController.SetHintGapRecorder(interviewHintGapRepo)
	companyValidator := company.NewCompanyValidationService(companyPublicRepo, aiClient)
	companyValidator.SetSearchBudget(companySearchBudget)
	companyValidator.SetSearchFlight(companySearchFlight)
	relationController.SetCompanyValidator(companyValidator)
	resumeService.SetCompanyValidator(companyValidator)
	resumeService.SetCompanyRepo(companyPublicRepo)
	// 企業briefの「重視傾向」が未生成なら1回だけ作る（#1124）。
	// DB の企業情報だけを材料にした安いモデルの1コールで、結果は全学生で使い回される。
	resumeService.SetPersonaEnsurer(jobFetcher)
	// DB に無い企業は取得して登録する。取得結果は companies に保存され、
	// 企業検索・マッチング・面接ヒントからも参照できるようになる（#1124）。
	resumeService.SetCompanyProvisioner(infoFetcher)
	adminCompanyController := admincontrollers.NewAdminCompanyController(companyRepo, auditLogService, gbizInfoService, aiClient)
	adminCompanyController.SetHintGapStore(interviewHintGapRepo)
	adminCompanyController.SetBusinessTagRepository(businessTagRepo)
	adminCompanyController.SetCorporateNumberSearcher(houjinBangouClient)
	adminCompanyController.SetCompanySearchGuards(companySearchBudget, companySearchFlight)
	adminCompanyController.SetSchoolRestrictionChecker(func(adminUserID uint) (bool, error) {
		restricted, _, err := schoolService.ResolveAdminAccess(adminUserID)
		return restricted, err
	})
	// コンストラクタが自前生成した infoFetcher には SetSharedSearch が掛からない。
	// 共有済みのものに差し替えないと、fetch-missing-batch で検索が統合されない(#1124)。
	adminCompanyController.SetInfoFetcher(infoFetcher)
	adminCompanyController.SetRelationsFetcher(relationsFetcher)
	adminCrawlController := admincontrollers.NewAdminCrawlController(crawlService, auditLogService)
	adminJobController := admincontrollers.NewAdminJobController(companyRepo, jobCategoryRepo, graduateRepo, auditLogService)
	adminAuditController := admincontrollers.NewAdminAuditController(auditLogService)
	// gBizINFO 公式 API を使った企業データ収集パイプライン
	// Mynavi・Rikunabi・CareerTasu スクレイパーは利用規約違反リスクのため削除 (#178)
	// 環境変数名の解決は config.LoadConfig に一本化する。
	// ここで os.Getenv("GBIZINFO_API_TOKEN") を直接読んでいたため、
	// GBIZINFO_API_KEY しか設定していない本番・staging では空文字が渡り、
	// 企業グラフの gBizINFO 取得だけが 401 になっていた。
	companyGraphPipeline := &scraper.Pipeline{
		GBiz:      scraper.NewGBizClient("", cfg.GBizInfoToken),
		Threshold: config.CompanyGraphThreshold(),
	}
	adminCompanyGraphController := admincontrollers.NewAdminCompanyGraphController(companyGraphPipeline, companyRepo, companyRelationRepo, auditLogService, aiClient)
	adminCompanyGraphController.SetRelationsFetcher(relationsFetcher)
	resumeController := resumecontrollers.NewResumeController(resumeService)

	// S3 upload service for interview videos (optional — skipped if env vars are not set)
	s3UploadService, s3Err := storage.NewS3UploadService()
	if s3Err != nil {
		slog.Warn("S3 upload service not available", "error", s3Err)
		s3UploadService = nil
	}
	var objectDeleter auth.ObjectDeleter
	if s3UploadService != nil {
		objectDeleter = s3UploadService
		logger.EnableS3ErrorArchive(s3UploadService)
	}
	userDeletionService := auth.NewUserDeletionService(repositories.NewUserWithdrawalRepository(db), objectDeleter, auditLogService)
	// パージのときに、採点モデルの学習用に書き出し済みのデータ（S3）も消す（#2168）。
	// 書き出しの設定（TRAINING_EXPORT_HMAC_KEY・TRAINING_EXPORT_S3_URI）が無ければ消さない（書き出しも動かない）。
	if trainingDeleter, err := scorerexport.NewUserDataDeleterFromEnv(context.Background(), os.Getenv,
		func(ctx context.Context, bucket string) (scorerexport.ObjectStore, error) {
			return scorerexport.NewS3Writer(ctx, bucket)
		}); err != nil {
		slog.Error("学習データの削除を設定できませんでした。パージで書き出し済みの学習データを消せません（cmd/training-export -sweep-only で消してください）", "error", err)
	} else if trainingDeleter != nil {
		userDeletionService.SetTrainingDataDeleter(trainingDeleter)
	}
	// 本人退会も、管理者による退会・日次のパージ・アクセス遮断と同じインスタンスを使う。
	authService.SetDeletionService(userDeletionService)
	adminOrganizationController := admincontrollers.NewAdminOrganizationController(organizationService)
	adminSchoolController := admincontrollers.NewAdminSchoolController(schoolService)
	adminSchoolController.SetOrganizationService(organizationService)
	// 掲載申請の審査キュー (#1507)。申請テーブルと承認リスト(school_company_approvals)を束ねる。
	adminSchoolAppController := admincontrollers.NewAdminSchoolApplicationController(
		schoolapproval.NewReviewService(repositories.NewSchoolCompanyApplicationRepository(db)),
		schoolService,
	)
	// 個別求人停止 (#1508)。承認済み企業の求人でも学校ごとに止められる。
	adminSchoolJobSuppressionController := admincontrollers.NewAdminSchoolJobSuppressionController(
		schoolapproval.NewSuppressionService(repositories.NewSchoolJobSuppressionRepository(db)),
		schoolService,
	)
	adminUserController := admincontrollers.NewAdminUserController(userRepo, auditLogService)
	adminUserController.SetDeletionService(userDeletionService)
	adminUserController.SetSchoolService(schoolService)
	interviewController := interviewcontrollers.NewInterviewController(interviewService, videoRepo, s3UploadService)
	realtimeController := interviewcontrollers.NewRealtimeController(interviewService, realtimeUsageService)
	adminInterviewController := admincontrollers.NewAdminInterviewController(interviewService, videoRepo, s3UploadService)
	adminInterviewController.SetCompanyQuestionRepo(interviewCompanyQuestionRepo)
	adminInterviewController.SetCompanyRepo(companyRepo)
	adminInterviewController.SetOpenAIClient(aiClient)
	adminInterviewController.SetAIBudget(aiBudgetService)
	adminInterviewController.SetUserAccessGuard(userDeletionService)
	adminInterviewController.SetSchoolAccess(userRepo, interviewSessionRepo, schoolService)
	adminJobController.SetSchoolAccess(schoolService)
	adminDashboardController := admincontrollers.NewAdminDashboardController(userRepo, interviewSessionRepo, interviewReportRepo)
	adminDashboardController.SetSchoolService(schoolService)
	adminDashboardController.SetOrganizationService(organizationService)
	adminDashboardController.SetFunnelSource(repositories.NewConversionFunnelRepository(db))
	adminCostsController := admincontrollers.NewAdminCostsController(apiCostService, realtimeUsageService, companySearchBudget)
	adminCostsController.SetInterviewCapacity(interviewCapacityGate)
	adminCostsController.SetOrganizationNames(repositories.NewOrganizationRepository(db))
	adminAIBudgetController := admincontrollers.NewAIBudgetController(aiBudgetService, auditLogService)
	userAIBudgetController := usercontrollers.NewAIBudgetController(aiBudgetService)
	adminVectorService := admin.NewAdminVectorService()
	adminVectorService.SetCompanyResearchRepository(companyResearchRepo)
	adminVectorService.SetUsageReporter(aiClient) // 再埋め込みの Web Search・要約の使用量（SOCAIAGENT-555）
	adminVectorController := admincontrollers.NewAdminVectorController(adminVectorService)
	profileRecalcService := flywheel.NewProfileRecalculationService(profileRecalcRepo, companyRepo)
	profileRecalcController := admincontrollers.NewAdminProfileRecalculationController(profileRecalcService)
	userScoreRecalculationService := admin.NewUserScoreRecalculationService(
		userWeightScoreRepo,
		repositories.NewUserScoreRecalculationRepository(db),
		chatService,
		matchingService,
	)
	userScoreRecalculationController := admincontrollers.NewUserScoreRecalculationController(userScoreRecalculationService)
	companyEntryService := company.NewCompanyEntryService(repositories.NewCompanyEntryRepository(db), userRepo, pendingRegistrationRepo, emailService)
	authService.SetCompanyOwnershipClaimer(companyEntryService)
	companyEntryController := companycontrollers.NewCompanyEntryController(companyEntryService)
	companyUserRepo := repositories.NewCompanyUserRepository(db)
	companyUserRefreshRepo := repositories.NewCompanyUserRefreshTokenRepository(db)
	companyUserService := companyauth.NewCompanyUserService(companyRepo, companyUserRepo, companyUserRefreshRepo, emailService, cfg.CompanyUserSecret)
	if qClient != nil {
		companyUserService.SetJobEnqueuer(qClient)
	}
	companyAuthController := companycontrollers.NewCompanyAuthController(companyUserService, termsPolicy)
	companyPortalController := companycontrollers.NewCompanyPortalController(companyUserService)
	adminCompanyUserController := companycontrollers.NewAdminCompanyUserController(companyUserService)
	releaseNoteService := release.NewReleaseNoteService(repositories.NewReleaseNoteRepository(db), userRepo, aiClient)
	releaseNoteController := releasecontrollers.NewReleaseNoteController(releaseNoteService)
	githubController := githubcontrollers.NewGitHubController(githubService, skillScoreService)
	esRewriteController := escontrollers.NewESRewriteController(aiClient)
	scheduleRepo := repositories.NewScheduleRepository(db)
	scheduleService := schedule.NewScheduleService(scheduleRepo)
	// Googleカレンダー連携
	googleTokenRepo := repositories.NewUserGoogleTokenRepository(db)
	calendarSyncService := schedule.NewCalendarSyncService(googleTokenRepo, scheduleRepo, oauthConfig)
	// 同期の送信待ちは DB に残し、保存直後と定期処理の両方から送る（SOCAIAGENT-830）。
	calendarSyncService.SetOutbox(repositories.NewCalendarSyncJobRepository(db), scheduleRepo)
	scheduleService.SetCalendarSyncService(calendarSyncService)
	// 取りこぼし（保存直後の送信の失敗・デプロイや OOM でのプロセス停止）を拾い直す。
	safego.Every(30*time.Second, false, calendarSyncService.RunPending)
	googleCalendarController := schedulecontrollers.NewGoogleCalendarController(calendarSyncService)
	// 面接官のカレンダー連携（SOCAIAGENT-923）。コールバックは学生の連携と同じで、state で振り分ける。
	// Microsoft は運営用の Entra テナントができてから Provider を足す。
	calendarProviders := map[string]calendarsvc.Provider{}
	if oauthConfig.GoogleCalendarCompany.ClientID != "" {
		calendarProviders[models.CalendarProviderGoogle] = calendarsvc.NewGoogleProvider(oauthConfig.GoogleCalendarCompany)
	}
	calendarConnectionService := calendarsvc.NewConnectionService(repositories.NewCalendarConnectionRepository(db), calendarProviders, config.TokenEncryptionKey())
	googleCalendarController.SetCompanyCallback(calendarConnectionService)
	scheduleController := schedulecontrollers.NewScheduleController(scheduleService)
	esReviewController := escontrollers.NewESReviewController(aiClient)
	// ES添削の結果を履歴として残し、前回との差分とスコア連携を行う(#1531)。
	esReviewRepo := repositories.NewESReviewRepository(db)
	esReviewController.SetReviewService(esreview.NewService(esReviewRepo, crossFeatureService))
	// アプリ内通知（#2033）。応募・スカウト・先生の案内・予定の前日と当日の朝に、学生へ知らせる
	notificationService := notificationsvc.NewService(repositories.NewNotificationRepository(db))
	// 予定の通知は、学生が設定でオンにしていればメールでも送る（SOCAIAGENT-603）。リンクは APP_URL を使う
	notificationService.SetReminderMailer(emailService, config.AppURL())
	appService := application.NewApplicationService(appStatusRepo, matchRepo, companyAccessRepo)
	appService.SetNotifier(notificationService)
	appService.SetScoreSnapshotReader(userWeightScoreRepo)
	appService.SetStatusEventRecorder(appStatusRepo)
	// 公開日時を過ぎた不採用を学生へ知らせる（SOCAIAGENT-911）。条件付き UPDATE で取るので、
	// 複数タスクで同時に走っても1件は1回だけ。予定の前日通知と同じ safego の定期実行を使う。
	safego.Every(time.Minute, false, func() { appService.NotifyDisclosedResults(time.Now()) })
	appController := applicationcontrollers.NewApplicationController(appService)
	appController.SetSchoolAccess(schoolService)
	// 本選考の選考ステップと面接の予定（SOCAIAGENT-911）。企業ポータルと学生の応募一覧で共有する。
	selectionRepo := repositories.NewSelectionRepository(db)
	appService.SetInterviewLister(selectionRepo)
	selectionService := application.NewSelectionService(appStatusRepo, selectionRepo, appService)
	appController.SetSelectionInterviews(selectionService)
	hrStudentAnalysisService := hr.NewStudentAnalysisService(
		companyAccessRepo,
		userRepo,
		crossFeatureService,
		userWeightScoreRepo,
		conversationContextRepo,
		interviewSessionRepo,
		interviewReportRepo,
		resumeRepo,
	)
	hrStudentAnalysisController := applicationcontrollers.NewHRStudentAnalysisController(hrStudentAnalysisService)
	// 企業ポータルの学生検索・タグ管理 (#1094)
	studentSearchRepo := repositories.NewStudentSearchRepository(db)
	companyStudentTagRepo := repositories.NewCompanyStudentTagRepository(db)
	studentSemanticClient := hr.NewStudentSemanticClient()
	studentSemanticClient.SetUsageReporter(aiClient) // 埋め込みの使用量を記録する（SOCAIAGENT-1082）
	hrStudentAnalysisService.SetIdentityRevealer(studentSearchRepo)
	// スカウト状態の一括付与にも使う（送信・テンプレートは後段で同じ repo を使う）
	scoutRepo := repositories.NewScoutRepository(db)
	studentSearchService := hr.NewStudentSearchService(studentSearchRepo, companyStudentTagRepo, studentSemanticClient, scoutRepo)
	industryRepo := repositories.NewIndustryRepository(db)
	companyStudentController := companycontrollers.NewCompanyStudentController(studentSearchService, hrStudentAnalysisService, industryRepo)
	companyStudentController.SetPseudonymKey(cfg.CompanyUserSecret)
	userPreferenceRepo := repositories.NewUserPreferenceRepository(db)
	// 希望条件の保存とプロフィール更新の両方から同じ同期処理を呼ぶ (#1094)
	scoutIndexSyncer := hr.NewStudentIndexSyncer(userPreferenceRepo, studentSemanticClient)
	scoutIndexSyncer.SetSubjectReader(subjectReader) // 自己PRなどの自由記述を、外の埋め込み API へ送る前に伏字にする
	authService.SetScoutIndexSyncer(scoutIndexSyncer)
	// 退会時のベクトル削除と、日次のリコンサイル(ReconcileScoutIndex)も同じ同期処理を使う（#1094, #1204）。
	userDeletionService.SetScoutIndexSyncer(scoutIndexSyncer)
	userPreferenceController := usercontrollers.NewUserPreferenceController(userpreference.NewService(userPreferenceRepo), scoutIndexSyncer, industryRepo)
	integratedProfileController := usercontrollers.NewIntegratedProfileController(crossFeatureService, interviewSessionRepo, resumeRepo)
	entitlementController := usercontrollers.NewEntitlementController(organizationService)
	entitlementController.SetSchoolService(schoolService)
	scoreValidationRepo := repositories.NewScoreValidationRepository(db)
	scoreValidationService := admin.NewScoreValidationService(scoreValidationRepo)
	scoreValidationController := admincontrollers.NewAdminScoreValidationController(scoreValidationService)
	// #203: 有効なキャリブレーション重みをマッチング計算へ適用（未アクティブなら全軸1.0）
	matchingService.SetCalibrationWeightReader(scoreValidationRepo)
	diagnosisQualityController := admincontrollers.NewAdminDiagnosisQualityController(diagnosisQualityService)
	collectiveInsightRepo := repositories.NewCollectiveInsightRepository(db)
	collectiveInsightService := flywheel.NewCollectiveInsightService(collectiveInsightRepo, userWeightScoreRepo)
	collectiveInsightController := insightcontrollers.NewCollectiveInsightController(collectiveInsightService)
	// 応募・選考更新から集合知ログを自動記録（FE の /actions 呼び出しに依存しない）
	appService.SetCollectiveInsight(collectiveInsightService)
	scraperSessionService := admin.NewScraperSessionService(scraperSessionRepo)
	scraperSessionController := admincontrollers.NewAdminScraperSessionController(scraperSessionService)

	e := newEchoServer(sentryOn, organizationService, db)

	// APIルートグループ
	api := e.Group("/api")
	routes.SetupTermsRoutes(e, api, termsPolicy, repositories.NewTermsConsentRepository(db),
		cfg.UserSecret, userDeletionService, organizationService, cfg.CompanyUserSecret, companyUserRepo)

	// ルーティング設定
	routes.SetupAuthRoutes(api, authController, oauthController, cfg.UserSecret, userDeletionService, organizationService)
	aiBudgetGuards := routes.NewAIBudgetGuards(aiBudgetService)
	routes.SetupChatRoutes(api, chatController, cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	routes.SetupCompanyRoutes(api, relationController, cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	// 学生向けの公開 API なので、登記照合のゲート（SOCAIAGENT-617）の掛かった取得を渡す
	researchChatService := company.NewResearchChatService(companyPublicRepo, companyResearchRepo, researchRAG, aiClient, repositories.NewResearchChatQuotaRepository(db))
	{
		ondemandLLM := companyfetch.NewLLM(aiClient)
		ondemandFill := company.NewResearchOnDemandFillService(companyResearchRepo, ondemandLLM, researchRAG, aiClient)
		ondemandFill.SetSearchBudget(companySearchBudget)
		researchChatService.SetOnDemandFiller(ondemandFill)
	}
	routes.SetupCompanyResearchRoutes(api, companycontrollers.NewResearchChatController(researchChatService, subjectReader), companycontrollers.NewSimilarController(companyRepo, researchRAG), cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	// 学生向けの企業検索（SOCAIAGENT-612）。業界・地域・職種で絞り込み、企業名順で返す
	routes.SetupCompanySearchRoutes(api, companysearchcontrollers.NewController(repositories.NewCompanySearchRepository(db)), cfg.UserSecret, userDeletionService, organizationService)
	industryWeightProfileRepo := repositories.NewIndustryWeightProfileRepository(db)
	teacherInsightService := teacher.NewStudentInsightService(userRepo, userWeightScoreRepo, industryRepo, industryWeightProfileRepo)
	// 低マッチのまま進行中の応募を教員一覧に出す（#1028）
	teacherInsightService.SetLowMatchReader(appStatusRepo)
	// 履歴書要対応を教員一覧に出す（#1030）
	teacherInsightService.SetResumeFactReader(resumeRepo)
	// 最終活動日と未活動の絞り込みを教員一覧に出す（#1573）
	teacherInsightService.SetLastActivityReader(userRepo)
	teacherInsightController := insightcontrollers.NewTeacherStudentInsightController(teacherInsightService)
	guidanceRepo := repositories.NewTeacherStudentGuidanceRepository(db)
	guidanceService := teacher.NewGuidanceService(guidanceRepo, userRepo)
	guidanceService.SetNotifier(notificationService)
	teacherGuidanceController := insightcontrollers.NewTeacherGuidanceController(guidanceService, schoolService)
	teacherESReviewController := insightcontrollers.NewTeacherESReviewController(esReviewRepo)
	studentGuidanceController := usercontrollers.NewStudentGuidanceController(guidanceService)
	growthController := usercontrollers.NewGrowthController(growthSnapshots, userRepo, schoolService)
	routes.SetupAdminRoutes(api, adminCompanyController, adminCrawlController, adminJobController, adminUserController, adminOrganizationController, adminSchoolController, adminSchoolAppController, adminSchoolJobSuppressionController, adminAuditController, adminCompanyGraphController, adminInterviewController, adminDashboardController, adminCostsController, profileRecalcController, userScoreRecalculationController, scoreValidationController, diagnosisQualityController, collectiveInsightController, scraperSessionController, adminVectorController, appController, teacherInsightController, teacherGuidanceController, teacherESReviewController, userRepo, schoolService, cfg.AdminSecret, adminAIBudgetController, growthController)
	routes.SetupResumeRoutes(api, resumeController, cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	routes.SetupResumeShareRoutes(api, resumecontrollers.NewResumeShareController(repositories.NewResumeShareRepository(db), resumeService, cfg.CompanyUserSecret), cfg.UserSecret, userDeletionService, organizationService, cfg.CompanyUserSecret, companyUserRepo, companyRepo)
	// 適性検査 第1段（#1678）。結果は source=assessment で user_weight_scores へ入り、マッチングへ合流する
	assessmentRepo := repositories.NewAssessmentRepository(db)
	matchingService.SetAssessmentScoreReader(assessmentRepo)
	// 本人が選んだ職種の募集がある企業を加点する（SOCAIAGENT-670。加点のみ・除外なし）
	jobPreferenceRepo := repositories.NewJobPreferenceRepository(db)
	matchingService.SetJobPreferenceReader(jobPreferenceRepo)
	// 希望（職種・分野・勤務地）への適合の段 → 志向の近さで並べる（SOCAIAGENT-850。MATCHING_PREFERENCE_TIER=off で従来の並び）
	matchingService.SetPreferenceReader(jobPreferenceRepo)
	assessmentService := assessmentsvc.NewService(assessmentRepo, matchingService, userWeightScoreRepo)
	assessmentService.SetGrowthRecorder(growthRecorder)
	routes.SetupAssessmentRoutes(api, assessmentcontrollers.NewController(assessmentService), cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	// 適性検査 第2段（#1675）。学校独自テンプレートはマッチングに合流させない
	routes.SetupAssessmentSchoolRoutes(api, assessmentcontrollers.NewSchoolController(assessmentsvc.NewSchoolService(assessmentRepo)), userRepo, schoolService, cfg.AdminSecret)
	// 教員と学生の相談（案内への返信・学生からの質問、#2028）
	consultationService := teacher.NewConsultationService(repositories.NewGuidanceMessageRepository(db))
	routes.SetupConsultationRoutes(api, consultationcontrollers.NewController(consultationService, guidanceService, schoolService), cfg.UserSecret, userDeletionService, organizationService, userRepo, schoolService, cfg.AdminSecret)

	// 適性検査 第3段: 能力検査（SOCAIAGENT-433）。言語・非言語の正答数を独立スコアとして持つ。
	// user_weight_scores へは書かない（10カテゴリへ変換する方法が無い）ので、
	// matchingService へは繋がない。性格検査とはテーブル・型・パスを分けている。
	abilityRepo := repositories.NewAbilityRepository(db)
	routes.SetupAbilityRoutes(api, abilitycontrollers.NewController(abilitysvc.NewService(abilityRepo)), cfg.UserSecret, userDeletionService, organizationService)
	routes.SetupInterviewRoutes(api, interviewController, realtimeController, cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	routes.SetupGitHubRoutes(api, githubController, cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	routes.SetupESRoutes(api, esRewriteController, esReviewController, cfg.UserSecret, userDeletionService, organizationService, aiBudgetGuards)
	routes.SetupScheduleRoutes(api, scheduleController, cfg.UserSecret, userDeletionService, organizationService)
	// 卒業生の進路実績（#2032）。学生の学校の実績を、氏名などを出さず人数で返す
	routes.SetupGraduateOutcomeRoutes(api, graduateoutcomecontrollers.NewController(graduateoutcomesvc.NewService(repositories.NewGraduateOutcomeRepository(db))), cfg.UserSecret, userDeletionService, organizationService)
	// 自己分析ポートフォリオ（#2030）。本人の診断・面接・ES・適性検査をまとめる
	routes.SetupPortfolioRoutes(api, portfoliocontrollers.NewController(portfoliosvc.NewService(repositories.NewPortfolioRepository(db), repositories.NewUserWeightScoreRepository(db))), cfg.UserSecret, userDeletionService, organizationService)
	routes.SetupNotificationRoutes(api, notificationcontrollers.NewController(notificationService), cfg.UserSecret, userDeletionService, organizationService)
	routes.SetupGoogleCalendarRoutes(api, googleCalendarController, cfg.UserSecret, userDeletionService, organizationService)
	routes.SetupCompanyCalendarRoutes(api, companycontrollers.NewCompanyPortalCalendarController(calendarConnectionService), cfg.CompanyUserSecret, companyUserRepo)
	routes.SetupApplicationRoutes(api, appController, hrStudentAnalysisController, cfg.UserSecret, userDeletionService, organizationService)
	// 企業ポータルのダッシュボードと応募者管理 (#1320)。
	// 応募・求人・学生の集計はそれぞれ既存のリポジトリを使い、新しいテーブルは作らない。
	companyPortalApplicationController := companycontrollers.NewCompanyPortalApplicationController(
		appService, companyRepo, studentSearchRepo,
	)
	companyPortalApplicationController.SetSelection(selectionService)
	// 面接の日程調整（SOCAIAGENT-923）。面接官の空き時間から候補を作り、学生が選んだら予定と面接（911）を作る。
	schedulingService := calendarsvc.NewSchedulingService(calendarConnectionService, repositories.NewSchedulingRepository(db),
		appStatusRepo, companyUserRepo, companyRepo, selectionService, notificationService)
	routes.SetupSchedulingRoutes(api, schedulecontrollers.NewSchedulingController(schedulingService),
		cfg.CompanyUserSecret, companyUserRepo, cfg.UserSecret, userDeletionService, organizationService)
	// 企業ポータルの求人管理 (#1321)。既存の CompanyRepository を使い、新しいテーブルは作らない。
	companyPortalJobController := companycontrollers.NewCompanyPortalJobController(
		companyportal.NewJobService(companyRepo),
	)
	companyPortalInterviewQuestionController := companycontrollers.NewCompanyPortalInterviewQuestionController(
		companyportal.NewInterviewQuestionService(interviewCompanyQuestionRepo),
	)
	// 自社プロフィール編集と担当者管理 (#1322)。
	// 担当者管理は既存の CompanyUserService をそのまま使う。
	companyPortalProfileController := companycontrollers.NewCompanyPortalProfileController(
		companyportal.NewProfileService(companyRepo), companyUserService,
	)
	// 学校への掲載申請 (#1506)。専用テーブル school_company_applications を使う。
	companyPortalSchoolApplicationController := companycontrollers.NewCompanyPortalSchoolApplicationController(
		companyportal.NewSchoolApplicationService(repositories.NewSchoolCompanyApplicationRepository(db)),
	)
	// スカウト送信・テンプレート (#1095)。scoutRepo は学生検索の状態付与でも作成済み。
	// 通知メールのリンクはデプロイが設定する APP_URL を使う。
	// FRONTEND_URL は staging / production に無く、未設定だと localhost になる。
	scoutService := companyportal.NewScoutService(scoutRepo, studentSearchRepo, userRepo, companyRepo, emailService, config.AppURL())
	scoutService.SetNotifier(notificationService)
	if qClient != nil {
		scoutService.SetJobEnqueuer(qClient)
	}
	if queueServer != nil {
		// 企業担当者の招待・再設定、スカウト通知のメール（SOCAIAGENT-953）
		queueServer.RegisterCompanyEmailHandlers(companyUserService, scoutService)
		if err := queueServer.Start(); err != nil {
			log.Printf("[queue] failed to start worker: %v", err)
		}
	}
	companyPortalScoutController := companycontrollers.NewCompanyPortalScoutController(scoutService)
	studentScoutController := usercontrollers.NewStudentScoutController(scoutService)
	routes.SetupCompanyAuthRoutes(api, companyAuthController, companyPortalController, companyPortalInterviewQuestionController, companyStudentController, companyPortalApplicationController, companyPortalJobController, companyPortalProfileController, companyPortalSchoolApplicationController, companyPortalScoutController, cfg.CompanyUserSecret, companyUserRepo, companyRepo)
	videoRetentionController := usercontrollers.NewInterviewVideoRetentionController(userRepo, schoolService)
	routes.SetupUserRoutes(api, integratedProfileController, entitlementController, userPreferenceController, studentGuidanceController, studentScoutController, cfg.UserSecret, userDeletionService, organizationService, userAIBudgetController, growthController, videoRetentionController, usercontrollers.NewUserSchoolsController(schoolService))
	routes.SetupCollectiveInsightRoutes(api, collectiveInsightController, cfg.UserSecret, userDeletionService, organizationService)
	// 学校向け外部 API（SOCAIAGENT-857）。INTEGRATION_API_ENABLED=true のときだけ /api/integrations/* を開く。
	integrationService := integrationsvc.NewService(repositories.NewIntegrationClientRepository(db), config.IntegrationTokenSecret())
	routes.SetupIntegrationRoutes(api, config.IntegrationAPIEnabled(), integrationService,
		integrationcontrollers.NewController(integrationService),
		admincontrollers.NewAdminIntegrationClientController(integrationService, schoolService, auditLogService),
		userRepo, cfg.AdminSecret)

	// 技術のマスターと学生の技術の3段階自己評価（SOCAIAGENT-920）。マッチングスコアには反映しない。
	technologyController := usercontrollers.NewTechnologyController(technology.NewService(repositories.NewTechnologyRepository(db)))
	routes.SetupTechnologyRoutes(api, technologyController, cfg.UserSecret, userDeletionService, organizationService, cfg.CompanyUserSecret, companyUserRepo)
	api.POST("/company-entry", companyEntryController.Submit, echoCompanyEntryRateLimit())
	// お問い合わせフォーム（SOCAIAGENT-895）。未ログインでも送れ、ログイン中ならユーザー ID を紐づける。
	contactInquiryRepo := repositories.NewContactInquiryRepository(db)
	contactNotifyEmails := config.ContactNotifyEmails()
	// 通知先が無い・送信手段が log なら、受け付けても誰にも届かないので 503 で断る（送ったふりをしない）
	if !emailService.CanDeliver() {
		contactNotifyEmails = nil
	}
	if len(contactNotifyEmails) == 0 {
		slog.Error("contact form disabled: CONTACT_NOTIFY_EMAILS is not set or mail transport is log")
	}
	contactController := contactcontrollers.NewController(contactsvc.NewService(contactInquiryRepo, contactsvc.AlertMailer{Email: emailService}, contactNotifyEmails, userRepo))
	routes.SetupContactRoutes(api, contactController, cfg.UserSecret, userDeletionService)
	api.GET("/whats-new", releaseNoteController.List, routes.EchoUserAuth(cfg.UserSecret, userDeletionService))
	routes.SetupCompanyEntryResendRoute(api, companyEntryController, userRepo, schoolService, cfg.AdminSecret)
	// 企業ユーザー招待・学習データ出力等は担当校に閉じない横断操作なので、
	// システム管理者（is_admin かつ担当校0件）だけに限定する（SOCAIAGENT-752）。
	// EchoRequireAdmin だと担当校付き is_admin も通るため、EchoRequirePlatformAdmin を使う。
	// SetupAdminRoutes の外で作られているため、グループに明示的に掛ける。
	adminEntry := api.Group("/admin", routes.EchoAdminAuth(userRepo, cfg.AdminSecret), routes.EchoRequirePlatformAdmin(schoolService))
	adminEntry.POST("/companies/:id/company-users", adminCompanyUserController.Invite)
	adminEntry.GET("/companies/:id/company-users", adminCompanyUserController.List)
	adminEntry.PATCH("/companies/:id/company-users/:userID", adminCompanyUserController.SetDisabled)
	// 学習データのエクスポート(#268)。候補者の発話と選考結果を含むためシステム管理者のみ。
	adminTrainingController := admincontrollers.NewAdminTrainingController(training.NewService(repositories.NewTrainingExportRepository(db)))
	// stats は件数しか返さない(個人情報を含まない)。運用から機械的に叩けるよう、
	// whats-new/ingest と同じサービス間認証にする。管理者になりすます形を避ける。
	api.GET("/admin/training/stats", adminTrainingController.Stats, routes.EchoStaticSecretAuth(cfg.ServiceSecret))
	// export は候補者の発話と選考結果を返すので、システム管理者本人の認証を要求する。
	adminEntry.GET("/training/export", adminTrainingController.Export)
	// CI(GitHub Actions)からのマシン間呼び出しのため、ログインユーザー前提のEchoAdminAuthではなく
	// 共有シークレットのみで認証する(#861)
	api.POST("/admin/whats-new/ingest", releaseNoteController.Ingest, routes.EchoStaticSecretAuth(cfg.ServiceSecret))

	startMaintenanceJobs(crawlService, userDeletionService, notificationService, pendingRegistrationRepo, refreshTokenRepo, companyUserRefreshRepo, scoreValidationService, apiCallLogRepo, contactInquiryRepo, videoretention.NewPurger(videoRepo, s3UploadService), videoUploadSweeper(videoRepo, s3UploadService), interviewService)

	startServer(e, cfg.ServerPort, interviewService, queueServer, crawlService)
}

func echoCompanyEntryRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.CompanyEntryRateLimiter.Allow(ip) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: 投稿回数の上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}
