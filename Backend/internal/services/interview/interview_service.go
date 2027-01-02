package interview

import (
	"Backend/domain/repository"
	"Backend/internal/aifailover"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/safego"
	"Backend/internal/services/costs"
	"Backend/internal/services/email"
	"Backend/internal/services/flywheel"
	"Backend/internal/services/interview/shadowscorer"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/polly"
	"golang.org/x/sync/singleflight"
)

// jobChBufferSize はフォールバック用レポート生成キューのバッファ長。
// 満杯時はブロックせず捨てる（#1062、offerReportJob 参照）。
const jobChBufferSize = 100

type InterviewService struct {
	sessionRepo  repository.InterviewSessionRepository
	utterRepo    repository.InterviewUtteranceRepository
	reportRepo   repository.InterviewReportRepository
	userRepo     repository.UserRepository
	emailService *email.EmailService
	openaiClient *openai.Client
	// speech は OpenAI の障害時に STT / LLM / TTS をローカルへ縮退させる（#1833）。
	// ローカルの接続先が未設定なら OpenAI だけを使う（今までと同じ）。
	speech *aifailover.Speech
	// polly は TTS_PROVIDER=polly のときの読み上げ（SOCAIAGENT-999）。nil なら OpenAI で読み上げる。
	polly                *polly.Client
	budgetGuard          interviewBudgetGuard
	realtimeUsageService *costs.RealtimeUsageService
	capacityGate         *CapacityGate
	crossFeature         *flywheel.CrossFeatureIntegrationService
	matchingRunner       MatchingRunner
	aiBudget             costs.AIBudgetStatusProvider
	companyQuestionRepo  repository.InterviewCompanyQuestionRepository
	questionStateRepo    repository.InterviewQuestionStateRepository
	// realtimeSaveLocks は同じセッションの Realtime 発話保存を直列にする。
	realtimeSaveLocks  sync.Map
	researchRepo       repository.InterviewResearchRepository
	researchTTL        time.Duration // 生成時に環境変数から1回だけ読む
	skipScoreThreshold *int          // 生成時に環境変数から1回だけ読む
	skillScoreRepo     SkillScoreReader
	companyRepo        shared.CompanyBriefReader
	resumeReader       ResumeTextReader
	jobCh              chan uint
	// workerStop を閉じると、処理中の1件が終わったあとでワーカーが抜ける。
	// jobCh 自体は閉じない。閉じると、停止後に残った FinishSession が
	// closed channel へ送って panic する。
	workerStop chan struct{}
	stopping   atomic.Bool
	// shutdownCtx は StopWorker の期限。nil のときは打ち切らない。
	shutdownCtx context.Context
	// workerCtx はワーカーで動くレポート生成の親。停止の期限を過ぎたら cancelWorker で
	// 取り消し、実行中の AI 呼び出しを止める（SOCAIAGENT-656）。nil なら context.Background。
	workerCtx    context.Context
	cancelWorker context.CancelFunc
	// reportJob はテストが生成処理を差し替える。nil なら generateReport。
	reportJob func(ctx context.Context, sessionID uint) error
	// activeReport は今生成している sessionID。0 は処理中でない。
	activeReport uint
	// inFlightJobs はフォールバック channel 経路の重複排除（Redis 経路の TaskID 相当、#1476）。
	// 投入時に登録し、worker が処理し終えるまで保持する。
	inFlightJobs         map[uint]struct{}
	inFlightMu           sync.Mutex
	workerOnce           sync.Once
	stopOnce             sync.Once
	workerWG             sync.WaitGroup
	workerStarted        atomic.Bool
	workerFinished       chan struct{}
	jobs                 shared.JobEnqueuer
	ownsCompany          func(userID, companyID uint) (bool, error)
	companyReadingCache  companyReadingCache
	companyReadingFlight singleflight.Group
	// schoolAccess は本人以外の管理者に課す担当校スコープ判定（SOCAIAGENT-687）。nil なら管理者も拒否する。
	schoolAccess SchoolAccessChecker
	// shadowStore は保存済みの結果を読むために常に入る。shadowScorer はフラグがオンのときだけ。
	// shadowMaskFor は学習書き出しと同じ伏字。未設定なら生テキストでは採点しない。
	// ローカル採点は interview_reports や user_weight_scores には書かない。
	shadowScorer  shadowscorer.InterviewScorer
	shadowStore   shadowScoreStore
	shadowMaskFor func(ctx context.Context, userID uint) (func(string) string, error)
}

// SchoolAccessChecker は admin ルートと同じ担当校スコープ判定（school.SchoolService が満たす）。
type SchoolAccessChecker interface {
	CanAdminAccessUser(isAdmin bool, actorID, targetOrganizationID uint, targetSchoolID *uint) (bool, error)
}

// SetSchoolAccess は担当校スコープ判定を注入する。未注入だと本人以外は管理者でも拒否する(fail-close)。
func (s *InterviewService) SetSchoolAccess(c SchoolAccessChecker) {
	s.schoolAccess = c
}

// SkillScoreReader はGitHubスキルスコア取得の最小インターフェース。
type SkillScoreReader interface {
	GetScores(userID uint) ([]models.SkillScore, error)
}

func NewInterviewService(
	sessionRepo repository.InterviewSessionRepository,
	utterRepo repository.InterviewUtteranceRepository,
	reportRepo repository.InterviewReportRepository,
	userRepo repository.UserRepository,
	emailService *email.EmailService,
	openaiClient *openai.Client,
	realtimeUsageService *costs.RealtimeUsageService,
) *InterviewService {
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	return &InterviewService{
		workerCtx:            workerCtx,
		cancelWorker:         cancelWorker,
		sessionRepo:          sessionRepo,
		utterRepo:            utterRepo,
		reportRepo:           reportRepo,
		userRepo:             userRepo,
		emailService:         emailService,
		openaiClient:         openaiClient,
		speech:               newSpeechFailover(openaiClient),
		polly:                newPollyFromEnv(),
		realtimeUsageService: realtimeUsageService,
		jobCh:                make(chan uint, jobChBufferSize),
		workerStop:           make(chan struct{}),
		workerFinished:       make(chan struct{}),
		inFlightJobs:         map[uint]struct{}{},
		researchTTL:          researchTTLFromEnv(),
		skipScoreThreshold:   skipScoreThresholdFromEnv(),
	}
}

// SetCapacityGate は面接の全体同時数の制限を注入する（オプション。nil なら制限なし）。
func (s *InterviewService) SetCapacityGate(g *CapacityGate) { s.capacityGate = g }

// SetCompanyQuestionRepo 企業別質問リポジトリを注入する（オプション）
func (s *InterviewService) SetCompanyQuestionRepo(r repository.InterviewCompanyQuestionRepository) {
	s.companyQuestionRepo = r
}

// SetQuestionStateRepo 面接質問キューリポジトリを注入する（オプション）
func (s *InterviewService) SetQuestionStateRepo(r repository.InterviewQuestionStateRepository) {
	s.questionStateRepo = r
}

// SetResearchRepo は Web 調査の質問候補を期限つきで読む保存先を注入する。
func (s *InterviewService) SetResearchRepo(r repository.InterviewResearchRepository) {
	s.researchRepo = r
}

// SetSkillScoreRepo GitHubスキルスコアリポジトリを注入する（オプション）
func (s *InterviewService) SetSkillScoreRepo(r SkillScoreReader) {
	s.skillScoreRepo = r
}

// SetCompanyRepo 企業共有キャッシュ参照用リポジトリを注入する（オプション）
func (s *InterviewService) SetCompanyRepo(r shared.CompanyBriefReader) {
	s.companyRepo = r
}

// MatchingRunner は面接スコア反映後の再マッチング面。
type MatchingRunner interface {
	CalculateMatching(ctx context.Context, userID uint, sessionID string) error
}

// SetCrossFeatureService 機能間連携サービスを注入する（オプション）
func (s *InterviewService) SetCrossFeatureService(cf *flywheel.CrossFeatureIntegrationService) {
	s.crossFeature = cf
}

// SetMatchingRunner は面接→スコア反映後の再マッチングを注入する（オプション）。
func (s *InterviewService) SetMatchingRunner(m MatchingRunner) {
	s.matchingRunner = m
}

// SetAIBudget は面接後の再マッチングで AI 理由を作る前の予算判定を設定する（#1776）。
func (s *InterviewService) SetAIBudget(p costs.AIBudgetStatusProvider) {
	s.aiBudget = p
}

// rematchContext は面接後の再マッチング用の context を作る。レポートのワーカーから
// 切り離して走るので、費用の配賦先（actor）と予算判定をここで載せる。
func (s *InterviewService) rematchContext(userID, organizationID uint) context.Context {
	ctx := usagectx.WithActor(context.Background(), userID, organizationID)
	return costs.WithUserAIBudgetCheck(ctx, s.aiBudget, userID)
}

// requestRematch は再マッチングを永続キューへ投入する。キュー未設定・投入失敗時は従来どおり
// その場の goroutine で実行する（SOCAIAGENT-824。メール・レポートと同じフォールバック方針）。
func (s *InterviewService) requestRematch(userID, orgID uint, sessionID string) {
	if s.jobs != nil {
		err := s.jobs.EnqueueMatchingRecalc(userID, orgID, sessionID)
		if err == nil {
			return
		}
		log.Printf("[Interview] enqueue rematch failed, fallback goroutine: %v", err)
	}
	safego.Go(func() {
		if err := s.matchingRunner.CalculateMatching(s.rematchContext(userID, orgID), userID, sessionID); err != nil {
			log.Printf("[CrossFeature] rematch after interview failed user=%d session=%s: %v\n", userID, sessionID, err)
		}
	})
}

// SetJobEnqueuer は面接レポート等の永続キュー投入先を設定する（#617）。
func (s *InterviewService) SetJobEnqueuer(j shared.JobEnqueuer) {
	s.jobs = j
}

// SetCompanyOwnerChecker は企業所有権判定を注入する（#1083 HR面接一覧）。未設定なら fail-closed。
func (s *InterviewService) SetCompanyOwnerChecker(fn func(userID, companyID uint) (bool, error)) {
	s.ownsCompany = fn
}

// GenerateReportForSession はキューワーカーから呼ばれるレポート生成エントリ（#617）。
func (s *InterviewService) GenerateReportForSession(ctx context.Context, sessionID uint) error {
	return s.generateReport(ctx, sessionID)
}

// enqueueReportGeneration は Redis キュー優先、未設定時は in-process channel。
//
// channel への送信は必ずノンブロッキングにする（#1062）。FinishSession は HTTP ハンドラから
// 同期的に呼ばれるため、バッファ(jobChBufferSize)が埋まった状態でブロッキング送信すると
// 面接終了APIがそのままハングし、goroutine が解放されない。
// 溢れた場合はレポート生成を諦めてエラーログに残す（本番は Redis 経路が primary で、
// そちらは asynq がジョブを永続化するため、この channel はフォールバック専用）。
//
// 戻り値は「ジョブが投入できたか」(#1476)。呼び出し元（再生成API）が成功応答を返すかの判断に使う。
func (s *InterviewService) enqueueReportGeneration(sessionID uint) bool {
	if s.jobs != nil {
		if err := s.jobs.EnqueueInterviewReport(sessionID); err != nil {
			log.Printf("[Interview] enqueue report failed, fallback channel: %v", err)
			return s.offerReportJob(sessionID)
		}
		return true
	}
	return s.offerReportJob(sessionID)
}

// offerReportJob は jobCh へノンブロッキングに投入する。投入できなければ false を返す。
//
// 同じセッションのジョブが控えている／処理中なら投入しない(#1476)。
// Redis 経路と違いこちらには asynq の重複排除が無く、生成が3分のUIタイムアウトを
// 超えて走っている間に再試行ボタンを押されると、レポート未保存のまま再投入できてしまう。
// 単一 worker でも2件目が続けて走るため、LLM 費用・レポート上書き・スコアの二重反映が起きる。
func (s *InterviewService) offerReportJob(sessionID uint) bool {
	if s.stopping.Load() {
		log.Printf("[Interview] shutdown 中のため session %d のレポート生成を見送りました", sessionID)
		return false
	}
	if !s.markReportJobInFlight(sessionID) {
		log.Printf("[Interview] report job already queued for session %d, skipped", sessionID)
		// 既に控えている＝望む状態なので、投入できたものとして扱う。
		return true
	}
	if s.stopping.Load() {
		s.clearReportJobInFlight(sessionID)
		log.Printf("[Interview] shutdown 中のため session %d のレポート生成を見送りました", sessionID)
		return false
	}
	select {
	case s.jobCh <- sessionID:
		return true
	default:
		// バッファ満杯。ここで待つと呼び出し元(FinishSession)ごとハングするため捨てる。
		// 手動で再生成できるよう sessionID をログに残す。
		s.clearReportJobInFlight(sessionID)
		log.Printf("[Interview] ERROR: report job queue full (cap=%d), dropped report generation for session %d",
			jobChBufferSize, sessionID)
		return false
	}
}

// markReportJobInFlight はセッションを処理中として登録する。既に登録済みなら false。
func (s *InterviewService) markReportJobInFlight(sessionID uint) bool {
	s.inFlightMu.Lock()
	defer s.inFlightMu.Unlock()
	if s.inFlightJobs == nil {
		s.inFlightJobs = map[uint]struct{}{}
	}
	if _, ok := s.inFlightJobs[sessionID]; ok {
		return false
	}
	s.inFlightJobs[sessionID] = struct{}{}
	return true
}

func (s *InterviewService) clearReportJobInFlight(sessionID uint) {
	s.inFlightMu.Lock()
	defer s.inFlightMu.Unlock()
	delete(s.inFlightJobs, sessionID)
}

type InterviewSessionResponse struct {
	ID                uint       `json:"id"`
	UserID            uint       `json:"user_id"`
	Status            string     `json:"status"`
	Language          string     `json:"language"`
	InterviewerGender string     `json:"interviewer_gender"`
	CompanyName       string     `json:"company_name"`
	Position          string     `json:"position"`
	StartedAt         *time.Time `json:"started_at,omitempty"`
	EndedAt           *time.Time `json:"ended_at,omitempty"`
	EstimatedCostUSD  float64    `json:"estimated_cost_usd"`
	TemplateVersion   string     `json:"template_version"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	// StudentName は管理者向けの一覧（ListAllSessionsAdmin）だけが入れる。ほかの経路では空で、JSON に出ない。
	StudentName  string `json:"user_name,omitempty"`
	StudentEmail string `json:"user_email,omitempty"`
}

type InterviewDetailResponse struct {
	Session    InterviewSessionResponse    `json:"session"`
	Utterances []models.InterviewUtterance `json:"utterances"`
	Report     *models.InterviewReport     `json:"report,omitempty"`
}

// PhraseSuggestion は面接回答中の弱い表現と言い換え候補を表す。
type PhraseSuggestion struct {
	Original    string   `json:"original"`
	Suggestions []string `json:"suggestions"`
}

// InterviewTrendPoint は面接トレンド分析の1データポイント。
type InterviewTrendPoint struct {
	SessionID     uint      `json:"session_id"`
	CreatedAt     time.Time `json:"created_at"`
	Logic         *float64  `json:"logic"`
	Specificity   *float64  `json:"specificity"`
	Ownership     *float64  `json:"ownership"`
	Communication *float64  `json:"communication"`
	Enthusiasm    *float64  `json:"enthusiasm"`
}

// TurnResult は1ターンの結果（AIテキスト + TTS音声バイト列）
type TurnResult struct {
	UserText               string
	AIText                 string
	Audio                  []byte
	CompanyReading         string
	CompanyReadingResolved bool
	QuestionSource         string
	QuestionCategory       string
	IsDeepening            bool
	TotalQuestions         int
	ResolvedCompanyID      uint
	CustomQuestionsEnabled bool
	// AIFallback はローカルへ縮退した工程（stt / llm / tts）。OpenAI だけで済んだら空（#1833）。
	AIFallback []string
	// STTFailed は音声経路で「（聞き取れませんでした）」扱いにしたこと（#1831）。
	// STT エラーだけでなく、書き起こしが空（無音・咳など）のときも true。
	// FE は連続回数を見て文字回答欄へ切り替える。テキスト回答経路では false。
	STTFailed bool
	// UtteranceSaveFailed はターンの発話を書き起こしへ保存できなかったことを示す（#1969）。
	// 面接は止めず、画面に「記録できていない」ことを出すために返す（#1476 と同じ扱い）。
	UtteranceSaveFailed bool
	// LimitReached は発話数・経過時間・予算の上限に達し、AI を呼ばずに締めの文を返したこと（SOCAIAGENT-696）。
	// FE はこれを受けて既存の終了経路（/finish）で面接を終え、途中までのレポートを作る。
	LimitReached bool
	LimitReason  string
}

func (s *InterviewService) estimateCost(start, end *time.Time) float64 {
	if start == nil || end == nil {
		return 0
	}
	minutes := end.Sub(*start).Minutes()
	if minutes < 0 {
		return 0
	}
	rate := shared.GetFloatEnv("INTERVIEW_COST_PER_MIN_USD", 0.18)
	return minutes * rate
}

func (s *InterviewService) isAllowed(actorID uint, ownerID uint) bool {
	if actorID == ownerID {
		return true
	}
	user, err := s.userRepo.GetUserByID(actorID)
	if err != nil || user == nil || !user.IsAdmin {
		return false
	}
	// 本人以外の管理者は、admin ルート（/api/admin/interviews）と同じ担当校スコープで判定する（SOCAIAGENT-687）。
	if s.schoolAccess == nil {
		log.Printf("[Interview] WARN: 担当校スコープ判定が未設定のため管理者の閲覧を拒否しました actor=%d", actorID)
		return false
	}
	owner, err := s.userRepo.GetUserByID(ownerID)
	if err != nil || owner == nil {
		return false
	}
	ok, err := s.schoolAccess.CanAdminAccessUser(true, actorID, owner.OrganizationID, owner.SchoolID)
	if err != nil {
		log.Printf("[Interview] WARN: 担当校スコープ判定に失敗したため拒否しました actor=%d: %v", actorID, err)
		return false
	}
	return ok
}

// redactTeacherReport は教員用レポートを見てよい実ロール（職員・管理者）以外には
// TeacherReportJSON を空にしたコピーを返す。ユーザーを引けない場合も除去する(fail-close)。
func (s *InterviewService) redactTeacherReport(actorID uint, report *models.InterviewReport) *models.InterviewReport {
	if report == nil {
		return nil
	}
	user, err := s.userRepo.GetUserByID(actorID)
	if err != nil {
		// 除去側に倒すが、DB 障害で職員のレポートが空になる原因を追えるよう残す
		log.Printf("[Interview] WARN: 教員用レポートの開示判定でユーザーを取得できず除去しました user=%d: %v", actorID, err)
	} else if user != nil && (user.IsAdmin || user.HasStaffRole()) {
		return report
	}
	sanitized := *report
	sanitized.TeacherReportJSON = ""
	return &sanitized
}

func toSessionResponse(session *models.InterviewSession) *InterviewSessionResponse {
	lang := session.Language
	if lang == "" {
		lang = "ja"
	}
	gender := session.InterviewerGender
	if gender == "" {
		gender = "female"
	}
	return &InterviewSessionResponse{
		ID:                session.ID,
		UserID:            session.UserID,
		Status:            session.Status,
		Language:          lang,
		InterviewerGender: gender,
		CompanyName:       session.CompanyName,
		Position:          session.Position,
		StartedAt:         session.StartedAt,
		EndedAt:           session.EndedAt,
		EstimatedCostUSD:  session.EstimatedCostUSD,
		TemplateVersion:   session.TemplateVersion,
		CreatedAt:         session.CreatedAt,
		UpdatedAt:         session.UpdatedAt,
	}
}

func toSessionResponses(sessions []models.InterviewSession) []InterviewSessionResponse {
	out := make([]InterviewSessionResponse, 0, len(sessions))
	for i := range sessions {
		out = append(out, *toSessionResponse(&sessions[i]))
	}
	return out
}
