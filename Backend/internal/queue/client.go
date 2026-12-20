package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"Backend/internal/safego"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

const (
	TaskEmailVerification   = "email:verification"
	TaskEmailReVerification = "email:reverification"
	TaskEmailRegistration   = "email:registration"
	TaskEmailPasswordReset  = "email:password_reset"
	// 企業向けメール（SOCAIAGENT-953）
	TaskEmailCompanyInvite        = "email:company_invite"
	TaskEmailCompanyPasswordReset = "email:company_password_reset"
	TaskEmailScoutOffer           = "email:scout_offer"
	TaskInterviewReport           = "interview:report"
	TaskDiagnosisQuality          = "diagnosis:quality"
	TaskMatchingRecalc            = "matching:recalculate"

	QueueDefault  = "default"
	QueueCritical = "critical"
	// QueueMatching は再マッチング専用のキュー。計算は長い（最悪 20 分規模）ので、メール・面接レポートと
	// 同じ枠で動かすと枠を占有して待たせる。別のワーカー（Server の matching）で並行数を決めて動かす（SOCAIAGENT-954）。
	QueueMatching = "matching"
)

// Client は asynq へのエンキューを担う（#617）。
type Client struct {
	client *asynq.Client
	// inspector は TaskID で重複排除したジョブの状態確認・削除に使う（EnqueueInterviewReport 参照）。
	inspector *asynq.Inspector
	rdb       *redis.Client
}

// NewClient は Redis クライアントから asynq Client を生成する。redis が nil なら nil。
func NewClient(rdb *redis.Client) *Client {
	if rdb == nil {
		return nil
	}
	opt := RedisOptFromClient(rdb)
	return &Client{client: asynq.NewClient(opt), inspector: asynq.NewInspector(opt), rdb: rdb}
}

// Close はクライアントを閉じる。
func (c *Client) Close() error {
	if c == nil || c.client == nil {
		return nil
	}
	if c.inspector != nil {
		_ = c.inspector.Close()
	}
	return c.client.Close()
}

// UserEmailPayload は学生の認証・再認証・パスワード再設定メールのペイロード（SOCAIAGENT-969）。
// 宛先・氏名は持たず、ワーカーが ID で DB から引き直す。Sealed は暗号化したトークン。
type UserEmailPayload struct {
	UserID uint   `json:"user_id"`
	Sealed string `json:"sealed"`
}

// RegistrationEmailPayload は仮登録メールのペイロード（SOCAIAGENT-969）。
// 仮登録にはユーザー行が無いので ID は持たず、宛先はワーカーがトークンで仮登録を引いて読む。
type RegistrationEmailPayload struct {
	Sealed string `json:"sealed"`
}

// CompanyEmailPayload は企業担当者の招待・パスワード再設定メールのペイロード（SOCAIAGENT-953）。
// 宛先・氏名は持たず、ワーカーが ID で DB から引き直す。Sealed は暗号化したトークン。
type CompanyEmailPayload struct {
	CompanyUserID uint   `json:"company_user_id"`
	Sealed        string `json:"sealed"`
}

// ScoutOfferPayload はスカウト通知メールのペイロード（SOCAIAGENT-953）。
// 学生向けの本文は実名入りで DB に残していないため、暗号化して Sealed に持つ。
type ScoutOfferPayload struct {
	ScoutID uint   `json:"scout_id"`
	UserID  uint   `json:"user_id"`
	Sealed  string `json:"sealed"`
}

// InterviewReportPayload は面接レポート生成ジョブのペイロード。
type InterviewReportPayload struct {
	SessionID uint `json:"session_id"`
}

// DiagnosisQualityPayload は診断妥当性評価ジョブのペイロード。
type DiagnosisQualityPayload struct {
	UserID    uint   `json:"user_id"`
	SessionID string `json:"session_id"`
}

// MatchingRecalcPayload は再マッチングジョブのペイロード。ID だけを持ち、スコアは worker が DB から読む。
type MatchingRecalcPayload struct {
	UserID         uint   `json:"user_id"`
	OrganizationID uint   `json:"organization_id"`
	SessionID      string `json:"session_id"`
}

func (c *Client) enqueue(taskType, queueName string, payload any, maxRetry int, timeout time.Duration, extra ...asynq.Option) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("queue client is not configured")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	task := asynq.NewTask(taskType, body)
	opts := []asynq.Option{
		asynq.Queue(queueName),
		asynq.MaxRetry(maxRetry),
		asynq.Timeout(timeout),
		asynq.Retention(24 * time.Hour),
	}
	opts = append(opts, extra...)
	info, err := c.client.Enqueue(task, opts...)
	if err != nil {
		return err
	}
	log.Printf("[queue] enqueued type=%s id=%s queue=%s", taskType, info.ID, info.Queue)
	return nil
}

// EnqueueEmailVerification は学生のメール認証のメールを投入する（SOCAIAGENT-969）。
func (c *Client) EnqueueEmailVerification(userID uint, token string) error {
	return c.enqueueUserEmail(TaskEmailVerification, userID, token)
}

// EnqueueEmailReVerification は長期未ログインの学生の再認証のメールを投入する（SOCAIAGENT-969）。
func (c *Client) EnqueueEmailReVerification(userID uint, token string) error {
	return c.enqueueUserEmail(TaskEmailReVerification, userID, token)
}

// EnqueueEmailPasswordReset は学生のパスワード再設定のメールを投入する（SOCAIAGENT-969）。
func (c *Client) EnqueueEmailPasswordReset(userID uint, token string) error {
	return c.enqueueUserEmail(TaskEmailPasswordReset, userID, token)
}

// EnqueueEmailRegistration は仮登録のメールを投入する（SOCAIAGENT-969）。
func (c *Client) EnqueueEmailRegistration(token string) error {
	sealed, err := seal(token, registrationEmailAAD())
	if err != nil {
		return err
	}
	return c.enqueueSealedEmail(TaskEmailRegistration, RegistrationEmailPayload{Sealed: sealed})
}

func (c *Client) enqueueUserEmail(taskType string, userID uint, token string) error {
	sealed, err := seal(token, userEmailAAD(taskType, userID))
	if err != nil {
		return err
	}
	return c.enqueueSealedEmail(taskType, UserEmailPayload{UserID: userID, Sealed: sealed})
}

// enqueueSealedEmail はメールを critical・5回再試行・2分で投入する。
// 完了したジョブは残さない（Retention は後勝ちで 0 に上書きする）。
func (c *Client) enqueueSealedEmail(taskType string, payload any) error {
	return c.enqueue(taskType, QueueCritical, payload, 5, 2*time.Minute, asynq.Retention(0))
}

// EnqueueCompanyInvite は企業担当者の招待メールを投入する（SOCAIAGENT-953）。
func (c *Client) EnqueueCompanyInvite(companyUserID uint, token string) error {
	sealed, err := seal(token, companyEmailAAD(TaskEmailCompanyInvite, companyUserID))
	if err != nil {
		return err
	}
	return c.enqueueSealedEmail(TaskEmailCompanyInvite, CompanyEmailPayload{CompanyUserID: companyUserID, Sealed: sealed})
}

// EnqueueCompanyPasswordReset は企業担当者のパスワード再設定メールを投入する（SOCAIAGENT-953）。
func (c *Client) EnqueueCompanyPasswordReset(companyUserID uint, token string) error {
	sealed, err := seal(token, companyEmailAAD(TaskEmailCompanyPasswordReset, companyUserID))
	if err != nil {
		return err
	}
	return c.enqueueSealedEmail(TaskEmailCompanyPasswordReset, CompanyEmailPayload{CompanyUserID: companyUserID, Sealed: sealed})
}

// EnqueueScoutOffer はスカウト通知メールを投入する（SOCAIAGENT-953）。
func (c *Client) EnqueueScoutOffer(scoutID, userID uint, message string) error {
	sealed, err := seal(message, scoutOfferAAD(scoutID, userID))
	if err != nil {
		return err
	}
	return c.enqueueSealedEmail(TaskEmailScoutOffer, ScoutOfferPayload{ScoutID: scoutID, UserID: userID, Sealed: sealed})
}

// interviewReportTimeout はレポート生成ジョブの1回あたりの実行時間上限。
const interviewReportTimeout = 10 * time.Minute

// InterviewReportTaskID はレポート生成ジョブのセッション単位の ID。
func InterviewReportTaskID(sessionID uint) string {
	return fmt.Sprintf("interview-report-%d", sessionID)
}

// EnqueueInterviewReport はレポート生成ジョブをセッション単位で重複排除して投入する(#1476)。
//
// 生成前のセッションへ FinishSession と RegenerateReport が重なると、同じセッションに
// 複数のジョブが走る。各ジョブが LLM を呼んで Upsert するため、費用が二重に掛かり、
// 後勝ちでレポートが上書きされ、スコアの移動平均も二重に効く。
//
// 重複排除は asynq.Unique ではなく asynq.TaskID で行う。
//   - Unique のロックは「投入からTTLまで」しか効かない。TTL(=1回の実行上限)は
//     キュー待ち＋最大3回の再試行を含まないため、再試行待ちのジョブに重ねて投入できてしまう。
//   - TaskID は pending/active/scheduled/retry の全状態と衝突するので、
//     ジョブが生きている間はずっと重複を弾ける。
//
// TaskID の弱点は「終わったタスク」とも衝突すること（Retention(24h) の completed、
// 再試行を使い切った archived）。ここを素通しにすると、#1476 で足した唯一の回復手段である
// 再生成が最大24時間塞がれる。そこで衝突時はタスクの状態を見て、
// 終わっているものだけ消してから入れ直す（＝回復は決して塞がらない）。
func (c *Client) EnqueueInterviewReport(sessionID uint) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("queue client is not configured")
	}
	taskID := InterviewReportTaskID(sessionID)
	err := c.enqueueInterviewReport(sessionID, taskID)
	if !errors.Is(err, asynq.ErrTaskIDConflict) {
		return err
	}
	replaceable, err := c.dropFinishedTask(QueueDefault, taskID)
	if err != nil {
		return err
	}
	if !replaceable {
		// まだ生きているジョブがある＝望む状態なので成功扱いにする。
		// ここでエラーを返すと呼び出し側がフォールバックの channel へ二重投入してしまう。
		log.Printf("[queue] interview report already queued session=%d", sessionID)
		return nil
	}
	err = c.enqueueInterviewReport(sessionID, taskID)
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		// 消した直後に別の要求が入れ直した。望む状態なので成功扱い。
		return nil
	}
	return err
}

func (c *Client) enqueueInterviewReport(sessionID uint, taskID string) error {
	return c.enqueue(TaskInterviewReport, QueueDefault, InterviewReportPayload{SessionID: sessionID},
		3, interviewReportTimeout, asynq.TaskID(taskID))
}

// dropFinishedTask は ID が衝突したタスクが「終わっている」なら削除し true を返す。
// 生きている（pending/active/scheduled/retry/aggregating）なら消さずに false を返す。
func (c *Client) dropFinishedTask(queueName, taskID string) (bool, error) {
	if c.inspector == nil {
		return false, nil
	}
	info, err := c.inspector.GetTaskInfo(queueName, taskID)
	switch {
	case errors.Is(err, asynq.ErrTaskNotFound), errors.Is(err, asynq.ErrQueueNotFound):
		// 衝突判定との間に消えた。入れ直してよい。
		return true, nil
	case err != nil:
		return false, err
	}
	if info.State != asynq.TaskStateArchived && info.State != asynq.TaskStateCompleted {
		return false, nil
	}
	log.Printf("[queue] replacing finished task id=%s state=%s", taskID, info.State)
	if err := c.inspector.DeleteTask(queueName, taskID); err != nil && !errors.Is(err, asynq.ErrTaskNotFound) {
		return false, err
	}
	return true, nil
}

func (c *Client) EnqueueDiagnosisQuality(userID uint, sessionID string) error {
	return c.enqueue(TaskDiagnosisQuality, QueueDefault, DiagnosisQualityPayload{UserID: userID, SessionID: sessionID}, 3, 5*time.Minute)
}

// matchingRecalcDelay は再マッチングの実行を遅らせる時間。この間（scheduled）に来た同一対象の
// 要求は1件に束ねる。worker は実行時点の最新スコアを読むので、待機中の重複は捨てて安全。
const matchingRecalcDelay = 10 * time.Second

const matchingRecalcPendingTTL = time.Hour

// matchingRecalcTimeout は再マッチング1回の上限。チャット後の計算（SOCAIAGENT-954）も載るので、
// 直接実行していたときの上限（チャットの matchingRunTimeout、30分）に揃える。
const matchingRecalcTimeout = 30 * time.Minute

// matchingRecalcMaxRetry は再マッチングのリトライ回数（試行は 3 回）。1 回の上限を 30 分にしたので、
// 失敗が続く 1 件が専用キューの枠を長く握らないよう、チャットを直接動かしていたとき（3 試行）に揃える（SOCAIAGENT-954）。
// 計算は DB の最新スコアから作り直すだけなので、使い切っても次の会話・面接・履歴書の投入でまた計算される。
const matchingRecalcMaxRetry = 2

// matchingRecalcQualityTTL は「計算が成功したら品質評価を投入する」印の寿命。後続フラグと同じにする。
const matchingRecalcQualityTTL = time.Hour

// MatchingRecalcTaskID は再マッチングジョブの ID（ユーザー×セッションで1件に束ねる）。
// 組織 ID は入れない。組織 ID の出どころはチャット（認証情報）・面接・履歴書で違い、食い違うと別の枠になって
// 同じ user_company_matches を並走して更新してしまう（#1167）。計算は組織 ID を使わないので、
// 組織 ID はペイロード（費用の配賦先）にだけ載せる（SOCAIAGENT-954）。
func MatchingRecalcTaskID(userID uint, sessionID string) string {
	return fmt.Sprintf("matching-recalc-%d-%s", userID, sessionID)
}

func matchingRecalcPendingKey(userID uint, sessionID string) string {
	return fmt.Sprintf("matching:recalc:pending:%d:%s", userID, sessionID)
}

func matchingRecalcQualityKey(userID uint, sessionID string) string {
	return fmt.Sprintf("matching:recalc:quality:%d:%s", userID, sessionID)
}

func (c *Client) markMatchingRecalcPending(userID uint, sessionID string) error {
	if c == nil || c.rdb == nil {
		return fmt.Errorf("queue client redis is not configured")
	}
	return c.rdb.Set(context.Background(), matchingRecalcPendingKey(userID, sessionID), "1", matchingRecalcPendingTTL).Err()
}

// finishMatchingRecalcAfterActive は計算が成功したジョブのハンドラ末尾から呼び、ジョブが active を抜けてから
// 後続フラグを読む。あれば後続を1件投入し、無ければ品質評価の印を取り出して品質評価を投入する。
//
// 後続フラグをハンドラの中で読むと、読んでから asynq が completed にするまでの間（まだ active）に来た投入が
// フラグだけ残して誰にも読まれず、その更新が次の投入まで反映されない。active を抜けた後に読めば、
// それより後の投入は active と判定されずに新しいジョブとして入るので、取りこぼさない（SOCAIAGENT-954）。
func (c *Client) finishMatchingRecalcAfterActive(p MatchingRecalcPayload) {
	if c == nil {
		return
	}
	id := MatchingRecalcTaskID(p.UserID, p.SessionID)
	safego.Go(func() {
		for range 50 {
			if c.inspector == nil {
				break
			}
			info, err := c.inspector.GetTaskInfo(QueueMatching, id)
			switch {
			case errors.Is(err, asynq.ErrTaskNotFound):
				c.followUpOrQuality(p)
				return
			case err != nil:
				log.Printf("[queue] matching recalc follow-up inspect failed id=%s: %v", id, err)
			case info.State != asynq.TaskStateActive:
				c.followUpOrQuality(p)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		// active を抜けたのを確かめられなかった。後続フラグは消さずに残す（次の投入の後に読まれる）。
		log.Printf("[queue] matching recalc follow-up timed out user=%d session=%s", p.UserID, p.SessionID)
	})
}

// followUpOrQuality は後続フラグがあれば後続を投入し、無ければ品質評価を投入する。
// 後続があるときは品質評価の印を残し、後続の成功時に投入する（最新の会話で計算した結果を評価する）。
func (c *Client) followUpOrQuality(p MatchingRecalcPayload) {
	pending, err := c.ConsumeMatchingRecalcPending(p.UserID, p.SessionID)
	if err != nil {
		log.Printf("[queue] matching recalc pending read failed user=%d session=%s: %v", p.UserID, p.SessionID, err)
		return
	}
	if !pending {
		c.enqueueQualityAfterRecalc(p)
		return
	}
	if err := c.EnqueueMatchingRecalc(p.UserID, p.OrganizationID, p.SessionID); err != nil {
		log.Printf("[queue] matching recalc follow-up enqueue failed user=%d session=%s: %v", p.UserID, p.SessionID, err)
		if err := c.markMatchingRecalcPending(p.UserID, p.SessionID); err != nil {
			log.Printf("[queue] matching recalc follow-up restore pending failed user=%d session=%s: %v", p.UserID, p.SessionID, err)
		}
	}
}

// enqueueQualityAfterRecalc は品質評価の印があれば取り出して品質評価を投入する。
// ここで失敗しても計算は済んでいるので、計算をやり直させない（ログだけ残す）。
func (c *Client) enqueueQualityAfterRecalc(p MatchingRecalcPayload) {
	marked, err := c.consumeMatchingRecalcQuality(p.UserID, p.SessionID)
	if err != nil {
		log.Printf("[queue] matching recalc quality mark read failed user=%d session=%s: %v", p.UserID, p.SessionID, err)
		return
	}
	if !marked {
		return
	}
	if err := c.EnqueueDiagnosisQuality(p.UserID, p.SessionID); err != nil {
		log.Printf("[queue] diagnosis quality enqueue after matching failed user=%d session=%s: %v", p.UserID, p.SessionID, err)
	}
}

// ConsumeMatchingRecalcPending は実行中に溜めた後続フラグを取り出す。あれば true。
func (c *Client) ConsumeMatchingRecalcPending(userID uint, sessionID string) (bool, error) {
	if c == nil || c.rdb == nil {
		return false, fmt.Errorf("queue client redis is not configured")
	}
	n, err := c.rdb.Del(context.Background(), matchingRecalcPendingKey(userID, sessionID)).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// EnqueueChatMatchingRecalc はチャット後の再マッチングを投入する（SOCAIAGENT-954）。
// 面接・履歴書と同じ枠（TaskID）に束ねるので、どのタスクから投入しても同じセッションの計算は1件ずつになる。
// 投入できたら「計算が成功したら品質評価を投入する」印を残す。印はワーカーが成功時に1回だけ取り出す
// （面接・履歴書からの投入では印を残さないので、品質評価は投入しない）。
// 印を残せなかったときも計算は投入済みなので成功を返す（品質評価が1回抜けるだけで、計算を二重にしない）。
func (c *Client) EnqueueChatMatchingRecalc(userID, orgID uint, sessionID string) error {
	if c == nil || c.rdb == nil {
		return fmt.Errorf("queue client redis is not configured")
	}
	if err := c.EnqueueMatchingRecalc(userID, orgID, sessionID); err != nil {
		return err
	}
	if err := c.rdb.Set(context.Background(), matchingRecalcQualityKey(userID, sessionID), "1", matchingRecalcQualityTTL).Err(); err != nil {
		log.Printf("[queue] matching recalc quality mark failed user=%d session=%s: %v", userID, sessionID, err)
	}
	return nil
}

// consumeMatchingRecalcQuality は品質評価の印を取り出す。あれば true（取り出すのは1回だけ）。
func (c *Client) consumeMatchingRecalcQuality(userID uint, sessionID string) (bool, error) {
	if c == nil || c.rdb == nil {
		return false, fmt.Errorf("queue client redis is not configured")
	}
	n, err := c.rdb.Del(context.Background(), matchingRecalcQualityKey(userID, sessionID)).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// EnqueueMatchingRecalc はチャット・面接レポート・履歴書レビュー後の再マッチングを永続化する（SOCAIAGENT-824・954）。
// 再計算は DB の最新スコアから作り直す冪等処理なので、リトライや二重実行で壊れない。
// 専用の matching キューに入れ、メール（critical）・面接レポートなど（default）とは別のワーカーで動かす。
//
// asynq.Unique は使わない。Unique のロックは active 中も保持されるため、実行中（スコアを読み終えた後）に
// 来た更新の投入が捨てられ、最新スコアが反映されない取りこぼしになる。
// 代わりに TaskID で束ね、衝突時に既存ジョブの状態で分岐する。
//   - pending/scheduled/retry/aggregating: これから最新を読むので捨てる（成功扱い）
//   - completed/archived: 終わったものを消して入れ直す
//   - active: 並走させず Redis に後続フラグだけ残し、終了後にワーカーが1件だけ再投入する
//
// 束ねたときの費用の配賦先（組織 ID）は、先に入っていたジョブのものになる。
func (c *Client) EnqueueMatchingRecalc(userID, orgID uint, sessionID string) error {
	id := MatchingRecalcTaskID(userID, sessionID)
	done, err := c.enqueueMatchingRecalcSlot(userID, orgID, sessionID, id)
	if err != nil {
		return err
	}
	if !done {
		return fmt.Errorf("matching recalc: enqueue incomplete user=%d session=%s", userID, sessionID)
	}
	return nil
}

// enqueueMatchingRecalcSlot は TaskID 枠へ投入する。done は「待機側で完了（成功扱いでよい）」。
func (c *Client) enqueueMatchingRecalcSlot(userID, orgID uint, sessionID, id string) (done bool, err error) {
	put := func() error {
		return c.enqueue(TaskMatchingRecalc, QueueMatching,
			MatchingRecalcPayload{UserID: userID, OrganizationID: orgID, SessionID: sessionID},
			matchingRecalcMaxRetry, matchingRecalcTimeout, asynq.TaskID(id), asynq.ProcessIn(matchingRecalcDelay))
	}
	err = put()
	if !errors.Is(err, asynq.ErrTaskIDConflict) {
		return err == nil, err
	}
	if c.inspector == nil {
		return false, err
	}
	info, gerr := c.inspector.GetTaskInfo(QueueMatching, id)
	switch {
	case errors.Is(gerr, asynq.ErrTaskNotFound):
		// 衝突判定との間に消えた。入れ直す。
	case gerr != nil:
		return false, gerr
	case info.State == asynq.TaskStateActive:
		if err := c.markMatchingRecalcPending(userID, sessionID); err != nil {
			return false, err
		}
		return true, nil
	case info.State == asynq.TaskStateArchived || info.State == asynq.TaskStateCompleted:
		if derr := c.inspector.DeleteTask(QueueMatching, id); derr != nil && !errors.Is(derr, asynq.ErrTaskNotFound) {
			return false, derr
		}
	default:
		// pending/scheduled/retry/aggregating: 待機中。これから最新を読むので捨ててよい。
		return true, nil
	}
	err = put()
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		// 消した直後に別要求が入れ直した。待機中なら望む状態。
		return true, nil
	}
	return err == nil, err
}

// RedisOptFromClient は go-redis Client から asynq の RedisConnOpt を作る。
func RedisOptFromClient(rdb *redis.Client) asynq.RedisClientOpt {
	return asynq.RedisClientOpt{
		Addr:     rdb.Options().Addr,
		Password: rdb.Options().Password,
		DB:       rdb.Options().DB,
		Username: rdb.Options().Username,
		// rediss://（ElastiCache の転送中暗号化）のとき TLS を引き継ぐ。落とすと asynq だけ平文で接続して失敗する。
		TLSConfig: rdb.Options().TLSConfig,
		// Redis が無応答のとき、メール等の投入が既定（dial 5秒・read 3秒）で HTTP を塞がないよう短くする。
		DialTimeout:  time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	}
}
