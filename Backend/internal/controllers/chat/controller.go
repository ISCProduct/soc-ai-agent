package chat

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/safego"
	"Backend/internal/services/chat"
	"Backend/internal/services/costs"
	"Backend/internal/services/diagnosis"
	"Backend/internal/services/email"
	ifaces "Backend/internal/services/interfaces"
	"Backend/internal/services/matching"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

type ChatController struct {
	chatService     ifaces.ChatService
	matchingService ifaces.MatchingService
	// 推薦へのフィードバック（SOCAIAGENT-670）。任意の依存（未注入なら記録しない）。
	feedback        MatchFeedback
	analysisService ifaces.AnalysisScoringService
	userRepo        repository.UserRepository
	emailService    ifaces.EmailService
	jobs            shared.JobEnqueuer
	quality         *diagnosis.QualityService
	matchingTimers  sync.Map // key: sessionID, value: *time.Timer（デバウンス用）
	matchingMu      sync.Mutex
	matchingRunning map[string]bool // key: sessionID, value: 実行中に捨てた要求があるか（多重起動防止 #1167、完了後に1回だけ再実行）
	aiBudget        costs.AIBudgetStatusProvider
}

const matchingRetryMaxAttempts = 3
const matchingDebounceDelay = 3 * time.Second

// matchingRunTimeout はバックグラウンドのマッチング計算1回分(リトライ込み)の上限（#1167）。
// #1061 で最悪所要が20分規模まで縮んだため、その1.5倍を打ち切り点にする。
// これを超えるのは入力規模か外部APIの異常であり、待ち続けるより goroutine と
// DB接続を解放した方がよい。本番は Fargate タスク1本のため滞留がそのまま他の
// リクエストのコネクション枯渇になる。
//
// ponytail: 打ち切りが実際に効くのは LLM 呼び出し(ctx を渡している)とリトライ待ちの間。
// リポジトリ層は ctx を受け取らないため、実行中のDBクエリ1本ぶんは超過しうる。
// そこまで詰めるならリポジトリの signature に ctx を通す必要がある。
const matchingRunTimeout = 30 * time.Minute

func NewChatController(chatService ifaces.ChatService, matchingService ifaces.MatchingService, analysisService ifaces.AnalysisScoringService, userRepo repository.UserRepository, emailService ifaces.EmailService) *ChatController {
	return &ChatController{
		chatService:     chatService,
		matchingService: matchingService,
		analysisService: analysisService,
		userRepo:        userRepo,
		emailService:    emailService,
	}
}

// SetAIBudget はバックグラウンドのマッチングで AI 理由を作る前の予算判定を設定する（#1776）。
// 設定しないと、上限を超えた利用者にも AI 理由の費用がかかる。
func (c *ChatController) SetAIBudget(p costs.AIBudgetStatusProvider) {
	c.aiBudget = p
}

// SetJobEnqueuer は診断妥当性ジョブ等の投入先を設定する。
func (c *ChatController) SetJobEnqueuer(j shared.JobEnqueuer) {
	c.jobs = j
}

// SetDiagnosisQualityService は recommendations に診断信頼度を載せるための参照先。
func (c *ChatController) SetDiagnosisQualityService(s *diagnosis.QualityService) {
	c.quality = s
}

func (c *ChatController) loadDiagnosisQuality(userID uint, sessionID string) (confidence int, flags []string, summary string) {
	if c.quality == nil {
		return 0, nil, ""
	}
	report, err := c.quality.FindReport(userID, sessionID)
	if err != nil || report == nil {
		return 0, nil, ""
	}
	return report.Confidence, diagnosis.ParseFlagsJSON(report.FlagsJSON), report.Summary
}

func parseEmailListFromEnv(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		addr := strings.TrimSpace(p)
		if addr != "" {
			out = append(out, addr)
		}
	}
	return out
}

// NotifyMatchingFailure はマッチングがリトライを使い切って失敗したことを運用者へメールで知らせる。
// キューのワーカー（SOCAIAGENT-954）からも呼ぶ。
func (c *ChatController) NotifyMatchingFailure(userID uint, sessionID string, err error) {
	c.notifyMatchingFailure(userID, sessionID, err)
}

func (c *ChatController) notifyMatchingFailure(userID uint, sessionID string, err error) {
	if c.emailService == nil {
		return
	}
	recipients := parseEmailListFromEnv("MATCHING_ALERT_EMAILS")
	if len(recipients) == 0 {
		return
	}
	subject := fmt.Sprintf("[SOC AI] Background matching failed (user=%d)", userID)
	body := fmt.Sprintf(
		"Background matching permanently failed after retries.\nuser_id=%d\nsession_id=%s\nerror=%v\n",
		userID,
		sessionID,
		err,
	)
	if sendErr := c.emailService.SendSystemAlertEmail(recipients, subject, body); sendErr != nil {
		log.Printf("[Chat] matching failure alert email failed: %v", sendErr)
	}
}

func (c *ChatController) runBackgroundMatching(userID uint, sessionID string) {
	// 同一セッションの計算が走っている間は捨てる（#1167）。
	// デバウンスは「まだ発火していないタイマー」しか止められないため、計算が数分かかると
	// 前の計算中に次が始まり、同じ user_company_matches 行への UPDATE が競合する。
	// 捨てた要求があれば、完了後に1回だけ再実行して最新のメッセージを反映する（何回捨てても1回）。
	if !c.startMatchingRun(sessionID) {
		log.Printf("[Chat] Background matching already running, rerun after completion: user=%d session=%s", userID, sessionID)
		return
	}
	defer func() {
		if c.finishMatchingRun(sessionID) {
			safego.Go(func() { c.runBackgroundMatching(userID, sessionID) })
		}
	}()

	// バックグラウンドには actor が届かない。載せないと AI 理由の費用が誰の予算にも入らない。
	// 予算判定もリクエストの context にしか載らないので、ここで載せ直す。
	ctx, cancel := context.WithTimeout(usagectx.WithActor(context.Background(), userID, 0), matchingRunTimeout)
	defer cancel()
	ctx = costs.WithUserAIBudgetCheck(ctx, c.aiBudget, userID)

	var lastErr error

retryLoop:
	for attempt := 1; attempt <= matchingRetryMaxAttempts; attempt++ {
		err := c.matchingService.CalculateMatching(ctx, userID, sessionID)
		if err == nil {
			log.Printf("[Chat] Background matching calculation completed: user=%d session=%s attempt=%d", userID, sessionID, attempt)
			c.enqueueDiagnosisQuality(userID, sessionID)
			return
		}
		lastErr = err

		// 打ち切り後のリトライは同じ ctx で必ず失敗するため、ここで止める。
		if ctx.Err() != nil {
			log.Printf("[Chat] Background matching aborted: user=%d session=%s attempt=%d err=%v reason=%v", userID, sessionID, attempt, err, ctx.Err())
			break
		}

		if attempt == matchingRetryMaxAttempts {
			break
		}

		wait := time.Duration(1<<(attempt-1)) * time.Second
		log.Printf("[Chat] Background matching calculation failed: user=%d session=%s attempt=%d/%d err=%v retry_in=%s", userID, sessionID, attempt, matchingRetryMaxAttempts, err, wait)
		// time.Sleep だと打ち切りを待てない。バックオフ中もキャンセルに応じる。
		select {
		case <-ctx.Done():
			// 打ち切りも「結果が出ていない」ことに変わりはないので、下のアラート経路へ合流する。
			log.Printf("[Chat] Background matching aborted during backoff: user=%d session=%s reason=%v", userID, sessionID, ctx.Err())
			break retryLoop
		case <-time.After(wait):
		}
	}

	log.Printf("[Chat] ALERT: background matching permanently failed: user=%d session=%s attempts=%d err=%v", userID, sessionID, matchingRetryMaxAttempts, lastErr)
	c.notifyMatchingFailure(userID, sessionID, lastErr)
}

// startMatchingRun は実行中の印を付ける。すでに実行中なら、捨てた要求として記録して false を返す。
func (c *ChatController) startMatchingRun(sessionID string) bool {
	c.matchingMu.Lock()
	defer c.matchingMu.Unlock()
	if _, running := c.matchingRunning[sessionID]; running {
		c.matchingRunning[sessionID] = true
		return false
	}
	if c.matchingRunning == nil {
		c.matchingRunning = map[string]bool{}
	}
	c.matchingRunning[sessionID] = false
	return true
}

// finishMatchingRun は実行中の印を外し、実行中に捨てた要求があったかを返す。
func (c *ChatController) finishMatchingRun(sessionID string) bool {
	c.matchingMu.Lock()
	defer c.matchingMu.Unlock()
	skipped := c.matchingRunning[sessionID]
	delete(c.matchingRunning, sessionID)
	return skipped
}

func (c *ChatController) enqueueDiagnosisQuality(userID uint, sessionID string) {
	if c.jobs == nil {
		log.Printf("[Chat] diagnosis quality skipped (no queue): user=%d session=%s", userID, sessionID)
		return
	}
	if err := c.jobs.EnqueueDiagnosisQuality(userID, sessionID); err != nil {
		log.Printf("[Chat] diagnosis quality enqueue failed: user=%d session=%s err=%v", userID, sessionID, err)
	}
}

// scheduleBackgroundMatching はチャット後のマッチング計算を予約する。
//
// キューがあれば、面接・履歴書と同じ再マッチングの永続キューへ投入する（SOCAIAGENT-954）。
// 同じセッションの計算はどのタスクからでも1件ずつになり、実行中に来た分は終了後に1回だけ再計算する。
// 品質評価は計算の成功後にワーカーが1回だけ投入する。デプロイで待機中の計算も消えない。
//
// キューが無い（Redis が無い環境）か投入に失敗したときは、このプロセスのタイマーで計算する。
// セッション単位でデバウンスし、連続メッセージでも最後のメッセージから matchingDebounceDelay 後に1回だけ実行する。
// 投入の失敗でチャットの応答を失敗にはしない。
func (c *ChatController) scheduleBackgroundMatching(userID, orgID uint, sessionID string) {
	if c.jobs != nil {
		err := c.jobs.EnqueueChatMatchingRecalc(userID, orgID, sessionID)
		if err == nil {
			return
		}
		log.Printf("[Chat] matching enqueue failed, fall back to in-process timer: user=%d session=%s err=%v", userID, sessionID, err)
	}
	c.scheduleMatchingTimer(userID, sessionID)
}

// scheduleMatchingTimer は、キューを使えないときにこのプロセスのタイマーで計算を予約する。
func (c *ChatController) scheduleMatchingTimer(userID uint, sessionID string) {
	// 既存タイマーがあればキャンセル
	if prev, ok := c.matchingTimers.Load(sessionID); ok {
		prev.(*time.Timer).Stop()
	}
	timer := time.AfterFunc(matchingDebounceDelay, func() {
		c.matchingTimers.Delete(sessionID)
		c.runBackgroundMatching(userID, sessionID)
	})
	c.matchingTimers.Store(sessionID, timer)
}

// checkSessionOwnership は session_id が既存セッションの場合、その所有者かを検証する。
// メッセージが1件も無い新規セッションは誰でも開始できるため許可する。
//
// 以前は session_id だけで全件読んで先頭1件の UserID を比較していたため、
// 「1セッションのメッセージは全て同一ユーザー」という不変条件に依存していた（#1156）。
// その不変条件は DB 制約でもクエリでも担保されていない。
//
// 「自分のメッセージが1件でもあれば許可」では不十分で、他人のメッセージが混在した
// セッションで双方が通ってしまう。session_id はクライアント採番（Math.random ベース）
// なので衝突・先回り書き込みがあり得る。よって他人の存在を常に確認し、
// 1件でもあれば双方に対して拒否する（フェイルクローズ）。
func (c *ChatController) ensureSessionNotOwnedByOthers(sessionID string, userID uint) error {
	hasOther, err := c.chatService.SessionHasOtherUserMessages(sessionID, userID)
	if err != nil {
		return err
	}
	if hasOther {
		return shared.ErrForbidden
	}
	// 他人がいない = 新規セッション or 自分のセッション。どちらも許可
	return nil
}

// checkSessionOwnership は所有者を検証したうえで自分の履歴を返す。
// 履歴が要らない呼び出し側は ensureSessionNotOwnedByOthers を使う
// （content TEXT を含む全件 SELECT を発行しないため）。
func (c *ChatController) checkSessionOwnership(sessionID string, userID uint) ([]models.ChatMessage, error) {
	if err := c.ensureSessionNotOwnedByOthers(sessionID, userID); err != nil {
		return nil, err
	}
	return c.chatService.GetChatHistoryForUser(sessionID, userID)
}

// Chat チャット処理
func (c *ChatController) Chat(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	var req chat.ChatRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}

	// user_id は認証ヘッダーから設定（リクエストボディの値は無視）
	req.UserID = userID

	if req.SessionID == "" || req.Message == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "Missing required fields")
	}
	// 長すぎる本文は AI へ渡す前に断る（SOCAIAGENT-702）
	if err := chat.ValidateChatMessageLength(req.Message); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	// 相談の意図（任意）。知らない値と、長すぎる自由記述は受け付けない
	if err := chat.ValidateConsultIntent(req.ConsultIntent, req.Message); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}

	// 既存セッションへの書き込みの場合、他ユーザーのセッションでないことを検証する（#946 IDOR対策）。
	// さらに NEW セッションの同時開始時には session_id の所有権を原子的に確定させ、
	// TOCTOU を防ぐ（#963）。この判定は他人のメッセージの有無によるフェイルクローズと同時に行う。
	if err := c.chatService.ClaimSessionOwnership(req.SessionID, userID); err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
		}
		return httpapi.InternalError(err)
	}
	if err := c.ensureSessionNotOwnedByOthers(req.SessionID, userID); err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
		}
		return httpapi.InternalError(err)
	}

	resp, err := c.chatService.ProcessChat(ctx.Request().Context(), req)
	if err != nil {
		return httpapi.InternalError(err)
	}

	// マッチング計算を非同期で予約する（同一セッションへの連続リクエストは1回にまとめる）。
	// 組織 ID は認証情報から取る（面接の再マッチングと同じ）。費用の配賦先にだけ使い、同じセッションの計算を束ねる枠には入れない。
	orgID, _ := middleware.OrganizationIDFromContext(ctx.Request().Context())
	c.scheduleBackgroundMatching(req.UserID, orgID, req.SessionID)

	return ctx.JSON(http.StatusOK, resp)
}

// GetHistory チャット履歴取得
func (c *ChatController) GetHistory(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	sessionID := ctx.QueryParam("session_id")
	if sessionID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "session_id is required")
	}

	history, err := c.checkSessionOwnership(sessionID, userID)
	if err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
		}
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, history)
}

// GetScores ユーザースコア取得
func (c *ChatController) GetScores(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	sessionID := ctx.QueryParam("session_id")
	if sessionID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "session_id is required")
	}

	scores, err := c.chatService.GetUserScores(userID, sessionID)
	if err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, models.NewUserWeightScoreResponses(scores))
}

// GetRecommendations トップ適性企業を取得
func (c *ChatController) GetRecommendations(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	sessionID := ctx.QueryParam("session_id")
	if sessionID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "session_id is required")
	}

	limit := httpapi.LimitQuery(ctx, "limit", 10)

	// 既存のマッチング結果を取得（事前計算済みを想定）
	log.Printf("[GetRecommendations] Fetching pre-calculated matches for user %d, session %s\n", userID, sessionID)
	matches, err := c.matchingService.GetTopMatches(ctx.Request().Context(), userID, sessionID, limit)
	log.Printf("[GetRecommendations] Retrieved %d matches in fast mode\n", len(matches))

	if err != nil || len(matches) == 0 {
		log.Printf("[GetRecommendations] No matching results found, returning empty result\n")
		diagnostics, diagErr := c.matchingService.GetDiagnostics(userID, sessionID)
		if diagErr != nil {
			log.Printf("[GetRecommendations] Diagnostics error: %v\n", diagErr)
		}

		userScores, scoreErr := c.chatService.GetUserScores(userID, sessionID)
		if scoreErr != nil {
			log.Printf("[GetRecommendations] Failed to load user scores for provisional status: %v\n", scoreErr)
			userScores = []models.UserWeightScore{}
		}

		evaluatedCategories := matching.CountEvaluatedCategories(userScores)
		diagConf, diagFlags, diagSummary := c.loadDiagnosisQuality(userID, sessionID)
		return ctx.JSON(http.StatusOK, matching.RecommendationResponse{
			Recommendations:     []matching.Recommendation{},
			Reason:              matching.EmptyRecommendationReason(diagnostics),
			Diagnostics:         diagnostics,
			EvaluatedCategories: evaluatedCategories,
			IsProvisional:       matching.IsRecommendationProvisional(evaluatedCategories, diagConf, diagFlags, 0),
			DiagnosisConfidence: diagConf,
			DiagnosisFlags:      diagFlags,
			DiagnosisSummary:    diagSummary,
		})
	}

	userScores, err := c.chatService.GetUserScores(userID, sessionID)
	if err != nil {
		log.Printf("[GetRecommendations] Failed to load user scores: %v\n", err)
		userScores = []models.UserWeightScore{}
	}
	evaluatedCategories := matching.CountEvaluatedCategories(userScores)
	// 理由文はマッチ度と同じ合流後の適性で書く（評価済みカテゴリ数はチャット診断の進み具合なので合流しない）
	reasonScores := c.matchingService.ReasonScores(userID, userScores)
	diagConf, diagFlags, diagSummary := c.loadDiagnosisQuality(userID, sessionID)

	displayed := matching.DisplayableMatches(matches)
	minAxes := matching.MinMatchedAxisCount(displayed)
	recs := matching.BuildRecommendations(displayed, reasonScores)
	c.attachFeedback(userID, recs)
	// 希望で並べたときは「希望に合う理由」と本人の希望を付ける（SOCAIAGENT-850）
	var preference *matching.PreferenceSummary
	if pref, ok := c.matchingService.SessionPreference(ctx.Request().Context(), userID, sessionID); ok && matching.PreferenceIsCurrent(pref, displayed) {
		matching.AttachPreference(recs, displayed, pref)
		preference = matching.PreferenceSummaryOf(pref)
	}
	return ctx.JSON(http.StatusOK, matching.RecommendationResponse{
		Preference:          preference,
		Recommendations:     recs,
		EvaluatedCategories: evaluatedCategories,
		IsProvisional:       matching.IsRecommendationProvisional(evaluatedCategories, diagConf, diagFlags, minAxes),
		DiagnosisConfidence: diagConf,
		DiagnosisFlags:      diagFlags,
		DiagnosisSummary:    diagSummary,
		MinMatchedAxisCount: minAxes,
	})
}

// attachFeedback は、本人の「合う／合わない」を推薦に付ける。読めなくても推薦は返す。
func (c *ChatController) attachFeedback(userID uint, recs []matching.Recommendation) {
	if c.feedback == nil || len(recs) == 0 {
		return
	}
	ids := make([]uint, 0, len(recs))
	for _, r := range recs {
		ids = append(ids, r.MatchID)
	}
	verdicts := c.feedback.Verdicts(userID, ids)
	for i := range recs {
		recs[i].Feedback = verdicts[recs[i].MatchID]
	}
}

// MatchFeedback は、推薦への「合う／合わない」の記録（matching.MatchFeedbackService）。
type MatchFeedback interface {
	Submit(userID, matchID uint, verdict string) error
	Verdicts(userID uint, matchIDs []uint) map[uint]string
}

// SetMatchFeedback は、推薦へのフィードバックの記録を有効にする。
func (c *ChatController) SetMatchFeedback(f MatchFeedback) { c.feedback = f }

// SubmitMatchFeedback は、推薦への「合う／合わない」を記録する (POST /api/chat/match-feedback)。
// verdict は fit / unfit / none（取り消し）。自由記述は受け付けない。
func (c *ChatController) SubmitMatchFeedback(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	if c.feedback == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "feedback is unavailable")
	}
	var req struct {
		MatchID uint   `json:"match_id"`
		Verdict string `json:"verdict"`
	}
	if err := ctx.Bind(&req); err != nil || req.MatchID == 0 || req.Verdict == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "match_id and verdict are required")
	}
	if err := c.feedback.Submit(userID, req.MatchID, req.Verdict); err != nil {
		switch {
		case errors.Is(err, matching.ErrInvalidFeedbackVerdict):
			return echo.NewHTTPError(http.StatusBadRequest, "verdict must be fit, unfit or none")
		case errors.Is(err, shared.ErrForbidden):
			return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
		case errors.Is(err, shared.ErrNotFound):
			return echo.NewHTTPError(http.StatusNotFound, "match not found")
		}
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]bool{"ok": true})
}

// ToggleFavorite お気に入りを付ける・外す (POST /api/chat/favorite)
// favorited を指定するとその値にする（冪等。SOCAIAGENT-1074）。未指定は旧クライアント互換で反転する。
func (c *ChatController) ToggleFavorite(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	var req struct {
		MatchID   uint  `json:"match_id"`
		Favorited *bool `json:"favorited"`
	}
	if err := ctx.Bind(&req); err != nil || req.MatchID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "match_id is required")
	}

	var err error
	if req.Favorited != nil {
		err = c.matchingService.SetFavorite(ctx.Request().Context(), req.MatchID, userID, *req.Favorited)
	} else {
		err = c.matchingService.ToggleFavorite(req.MatchID, userID)
	}
	if err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
		}
		if errors.Is(err, shared.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "match not found")
		}
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]bool{"ok": true})
}

// GetAxisBreakdown は GET /api/chat/matches/:id/axes（本人の推薦1件の、軸別のマッチの内訳。SOCAIAGENT-611）。
// 他人の推薦・存在しない推薦は 404（ID の有無を探らせない）。
func (c *ChatController) GetAxisBreakdown(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	matchID, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || matchID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "id が不正です")
	}
	out, err := c.matchingService.GetAxisBreakdown(uint(matchID), userID)
	if errors.Is(err, shared.ErrNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "match not found")
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, out)
}

// GetMyAxisScores は GET /api/chat/axis-scores?session_id=（本人の診断の10軸のスコア。SOCAIAGENT-611）。
// 「軸ごとの内訳」と同じく、適性検査を合流させた値を返す（/api/chat/scores は合流前のチャット由来の値）。
func (c *ChatController) GetMyAxisScores(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	sessionID := ctx.QueryParam("session_id")
	if sessionID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "session_id is required")
	}
	out, err := c.matchingService.GetMyAxisScores(userID, sessionID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"axes": out})
}

// GetFavorites は過去の診断を含め、お気に入り企業を1社1行で返す (GET /api/chat/favorites)
func (c *ChatController) GetFavorites(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	if c.matchingService == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "matching service not available")
	}

	// ユーザーIDは認証だけを見る。クエリの user_id では他人のお気に入りを読めない。
	limit := httpapi.LimitQuery(ctx, "limit", 50)
	offset := httpapi.IntQuery(ctx, "offset", 0)
	matches, total, companyIDs, err := c.matchingService.ListFavoriteCompanies(ctx.Request().Context(), userID, offset, limit)
	if err != nil {
		return httpapi.InternalError(err)
	}
	// 0件を null にすると、画面が空の案内ではなく読み込み失敗になる。
	// 末尾を超えた offset も空配列で返し、画面が前のページへ戻れるようにする。
	recommendations := matching.BuildRecommendations(matches, nil)
	if recommendations == nil {
		recommendations = []matching.Recommendation{}
	}
	resp := matching.RecommendationResponse{
		Recommendations: recommendations,
		Total:           total,
	}
	if len(companyIDs) > 0 {
		resp.FavoriteCompanyIDs = companyIDs
	}
	return ctx.JSON(http.StatusOK, resp)
}

// RemoveFavoriteCompany は企業のお気に入りを診断をまたいで外す (POST /api/chat/favorites/remove)
func (c *ChatController) RemoveFavoriteCompany(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	var req struct {
		CompanyID uint `json:"company_id"`
	}
	if err := ctx.Bind(&req); err != nil || req.CompanyID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "company_id is required")
	}
	if c.matchingService == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "matching service not available")
	}
	if err := c.matchingService.UnfavoriteCompany(ctx.Request().Context(), userID, req.CompanyID); err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]bool{"ok": true})
}

// GetAnalysisSummary 4分析スコアと進捗を取得
func (c *ChatController) GetAnalysisSummary(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	sessionID := ctx.QueryParam("session_id")
	if sessionID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "session_id is required")
	}

	if c.analysisService == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "analysis service not available")
	}

	summary, err := c.analysisService.BuildAnalysisSummary(ctx.Request().Context(), userID, sessionID)
	if err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, summary)
}

// SendReport チャット分析結果をメールで送信
func (c *ChatController) SendReport(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	var req struct {
		SessionID string `json:"session_id"`
	}
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.SessionID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "session_id is required")
	}

	// ユーザー情報取得
	user, err := c.userRepo.GetUserByID(userID)
	if err != nil || user == nil {
		return echo.NewHTTPError(http.StatusNotFound, "User not found")
	}

	// ゲストユーザーは送信不可
	if user.IsGuest {
		return echo.NewHTTPError(http.StatusForbidden, "Guest users cannot receive email reports")
	}

	// 分析サマリー取得
	summary, err := c.analysisService.BuildAnalysisSummary(ctx.Request().Context(), userID, req.SessionID)
	if err != nil {
		return httpapi.InternalError(err)
	}

	// おすすめ企業取得（最大5件）。メールは希望の段の見出しを出さないので、志向の近さの順（SOCAIAGENT-850）
	matches, _ := c.matchingService.GetTopMatchesByScore(ctx.Request().Context(), userID, req.SessionID, 5)
	userScores, _ := c.chatService.GetUserScores(userID, req.SessionID)
	userScores = c.matchingService.ReasonScores(userID, userScores)

	var companies []email.EmailReportCompany
	for i, match := range matches {
		if match.Company.ID == 0 {
			continue
		}
		companies = append(companies, email.EmailReportCompany{
			Rank:   i + 1,
			Name:   match.Company.Name,
			Score:  int(match.MatchScore),
			Reason: matching.BuildMatchReason(match, userScores),
		})
	}

	// メール送信
	if err := c.emailService.SendAnalysisReport(user, summary, companies, req.SessionID); err != nil {
		log.Printf("[SendReport] Failed to send email: %v\n", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to send email")
	}

	return ctx.JSON(http.StatusOK, map[string]string{
		"message": "分析レポートを " + user.Email + " に送信しました",
	})
}

// GetSessions ユーザーのチャットセッション一覧を取得
func (c *ChatController) GetSessions(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}

	sessions, err := c.chatService.GetUserChatSessions(userID)
	if err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, sessions)
}
