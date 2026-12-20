package queue

import (
	"Backend/internal/safego"
	"context"
	"encoding/json"
	"fmt"
	"log"

	"Backend/internal/logsafe"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// UserEmailDeliverer は学生向けメール（認証・再認証・仮登録・パスワード再設定）を送る面（SOCAIAGENT-969）。
// 宛先・氏名は ID（仮登録はトークン）で DB から引き直す。送信失敗は error を返し、asynq に再試行させる。
type UserEmailDeliverer interface {
	DeliverVerificationEmail(ctx context.Context, userID uint, token string) error
	DeliverReVerificationEmail(ctx context.Context, userID uint, token string) error
	DeliverPasswordResetEmail(ctx context.Context, userID uint, token string) error
	DeliverRegistrationEmail(ctx context.Context, token string) error
	// DeliverLegacyPasswordResetEmail は旧形式（SOCAIAGENT-969 より前）のパスワード再設定のジョブを送る。
	// 旧形式にはユーザー ID が無いので、メールアドレスでユーザーを引いてから、新形式と同じくトークンを照合する。
	// 旧形式のジョブが残らなくなったら（次のリリースで）消す。
	DeliverLegacyPasswordResetEmail(ctx context.Context, email, token string) error
}

// InterviewReportGenerator は面接レポート生成面。
type InterviewReportGenerator interface {
	GenerateReportForSession(ctx context.Context, sessionID uint) error
}

// DiagnosisQualityRunner は診断妥当性評価面。
type DiagnosisQualityRunner interface {
	RunDiagnosisQuality(ctx context.Context, userID uint, sessionID string) error
}

// MatchingRecalculator は再マッチング面。費用の配賦先・予算判定の context は実装側が作る。
type MatchingRecalculator interface {
	RecalculateMatching(ctx context.Context, userID, orgID uint, sessionID string) error
}

// MatchingRecalculatorFunc は関数を MatchingRecalculator として使うための型。
type MatchingRecalculatorFunc func(ctx context.Context, userID, orgID uint, sessionID string) error

func (f MatchingRecalculatorFunc) RecalculateMatching(ctx context.Context, userID, orgID uint, sessionID string) error {
	return f(ctx, userID, orgID, sessionID)
}

// CompanyEmailDeliverer は企業担当者の招待・パスワード再設定メールを送る面（SOCAIAGENT-953）。
// 宛先は ID で DB から引き直す。送信失敗は error を返し、asynq に再試行させる。
type CompanyEmailDeliverer interface {
	DeliverCompanyInvite(ctx context.Context, companyUserID uint, token string) error
	DeliverCompanyPasswordReset(ctx context.Context, companyUserID uint, token string) error
}

// ScoutOfferDeliverer はスカウト通知メールを送る面（SOCAIAGENT-953）。
type ScoutOfferDeliverer interface {
	DeliverScoutOffer(ctx context.Context, scoutID, userID uint, message string) error
}

// Server は asynq ワーカーを起動する（#617）。
type Server struct {
	server *asynq.Server
	mux    *asynq.ServeMux
}

// NewServer は Redis から asynq Server を構築する。
func NewServer(rdb *redis.Client) *Server {
	if rdb == nil {
		return nil
	}
	srv := asynq.NewServer(RedisOptFromClient(rdb), asynq.Config{
		Concurrency: 4,
		Queues: map[string]int{
			QueueCritical: 6,
			QueueDefault:  3,
		},
		ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
			log.Printf("[queue] task failed type=%s err=%v", task.Type(), err)
		}),
	})
	return &Server{server: srv, mux: asynq.NewServeMux()}
}

// RegisterHandlers はメール・面接レポート・診断妥当性のハンドラを登録する。
func (s *Server) RegisterHandlers(email UserEmailDeliverer, interview InterviewReportGenerator, diagnosis DiagnosisQualityRunner) {
	if s == nil {
		return
	}
	s.mux.HandleFunc(TaskEmailVerification, handleUserEmail(TaskEmailVerification, email.DeliverVerificationEmail, nil))
	s.mux.HandleFunc(TaskEmailReVerification, handleUserEmail(TaskEmailReVerification, email.DeliverReVerificationEmail, nil))
	s.mux.HandleFunc(TaskEmailRegistration, handleRegistrationEmail(email))
	s.mux.HandleFunc(TaskEmailPasswordReset, handleUserEmail(TaskEmailPasswordReset, email.DeliverPasswordResetEmail, email.DeliverLegacyPasswordResetEmail))
	s.mux.HandleFunc(TaskInterviewReport, handleInterviewReport(interview))
	s.mux.HandleFunc(TaskDiagnosisQuality, handleDiagnosisQuality(diagnosis))
}

// RegisterCompanyEmailHandlers は企業向けメールのハンドラを登録する。Start より前に呼ぶこと。
func (s *Server) RegisterCompanyEmailHandlers(company CompanyEmailDeliverer, scout ScoutOfferDeliverer) {
	if s == nil {
		return
	}
	s.mux.HandleFunc(TaskEmailCompanyInvite, handleCompanyEmail(TaskEmailCompanyInvite, company.DeliverCompanyInvite))
	s.mux.HandleFunc(TaskEmailCompanyPasswordReset, handleCompanyEmail(TaskEmailCompanyPasswordReset, company.DeliverCompanyPasswordReset))
	s.mux.HandleFunc(TaskEmailScoutOffer, handleScoutOffer(scout))
}

// RegisterMatchingHandler は再マッチングのハンドラを登録する。Start より前に呼ぶこと。
// qc は実行中に溜めた後続要求を終了後に再投入するために使う（並走させない）。
func (s *Server) RegisterMatchingHandler(m MatchingRecalculator, qc *Client) {
	if s == nil {
		return
	}
	s.mux.HandleFunc(TaskMatchingRecalc, handleMatchingRecalc(m, qc))
}

// Start はブロッキングせずにワーカーを開始する。
func (s *Server) Start() error {
	if s == nil || s.server == nil {
		return nil
	}
	safego.Go(func() {
		log.Printf("[queue] asynq worker starting")
		if err := s.server.Run(s.mux); err != nil {
			log.Printf("[queue] asynq worker stopped: %v", err)
		}
	})
	return nil
}

// Shutdown はワーカーを停止する。
func (s *Server) Shutdown() {
	if s == nil || s.server == nil {
		return
	}
	s.server.Shutdown()
}

// legacyUserEmailPayload は SOCAIAGENT-969 より前の学生向けメールのジョブのペイロード（宛先・トークンが平文）。
// ローリングデプロイ中は旧タスクの API がこの形で積み続け、新タスクのワーカーが取り出す。
// 宛先は使わず、ID・トークンで新形式と同じ DB の照合を通してから送る。旧形式のジョブが残らなくなったら（次のリリースで）消す。
type legacyUserEmailPayload struct {
	UserID uint   `json:"user_id"`
	Email  string `json:"email"`
	Token  string `json:"token"`
}

// handleUserEmail は学生向けメールのジョブを送る（SOCAIAGENT-969）。
// sealed の無い旧形式のジョブは、旧ペイロードのトークンで同じ照合を通して送る（handleLegacyUserEmail）。
// 壊れた・復号できない（別のジョブから付け替えた）ペイロードは再試行しない。
// 返すエラーは asynq の ErrorMsg（Redis）とログに残るので、ID だけを載せ、送信エラー文中のメールアドレスは伏せる。
// legacyByEmail は、旧形式にユーザー ID が無い種別（パスワード再設定）でメールアドレスから送るためのもの。無ければ nil。
func handleUserEmail(taskType string, deliver func(ctx context.Context, userID uint, token string) error,
	legacyByEmail func(ctx context.Context, email, token string) error) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p UserEmailPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("decode payload: %v: %w", err, asynq.SkipRetry)
		}
		if p.Sealed == "" {
			return handleLegacyUserEmail(ctx, taskType, t.Payload(), deliver, legacyByEmail)
		}
		token, err := unseal(p.Sealed, userEmailAAD(taskType, p.UserID))
		if err != nil {
			return fmt.Errorf("unseal user_id=%d: %v: %w", p.UserID, err, asynq.SkipRetry)
		}
		if err := deliver(ctx, p.UserID, token); err != nil {
			return fmt.Errorf("send user_id=%d: %s", p.UserID, logsafe.RedactEmails(err.Error()))
		}
		return nil
	}
}

// handleLegacyUserEmail は旧形式の学生向けメールのジョブを送る。ユーザー ID があれば ID で、無ければ（パスワード再設定）
// メールアドレスでユーザーを引き、どちらも配送側で今のトークンと照合してから DB の宛先へ送る。トークンの無いジョブは送らずに完了する。
func handleLegacyUserEmail(ctx context.Context, taskType string, payload []byte,
	deliver func(ctx context.Context, userID uint, token string) error,
	legacyByEmail func(ctx context.Context, email, token string) error) error {
	var legacy legacyUserEmailPayload
	if err := json.Unmarshal(payload, &legacy); err != nil {
		return fmt.Errorf("decode legacy payload: %v: %w", err, asynq.SkipRetry)
	}
	var err error
	switch {
	case legacy.Token == "":
		log.Printf("[queue] legacy email job without token discarded type=%s user_id=%d", taskType, legacy.UserID)
		return nil
	case legacy.UserID != 0:
		log.Printf("[queue] legacy email job type=%s user_id=%d", taskType, legacy.UserID)
		err = deliver(ctx, legacy.UserID, legacy.Token)
	case legacyByEmail != nil && legacy.Email != "":
		log.Printf("[queue] legacy email job type=%s (by address)", taskType)
		err = legacyByEmail(ctx, legacy.Email, legacy.Token)
	default:
		log.Printf("[queue] legacy email job without recipient discarded type=%s", taskType)
		return nil
	}
	if err != nil {
		return fmt.Errorf("send legacy type=%s user_id=%d: %s", taskType, legacy.UserID, logsafe.RedactEmails(err.Error()))
	}
	return nil
}

// handleRegistrationEmail は仮登録のメールのジョブを送る（SOCAIAGENT-969）。扱いは handleUserEmail と同じ。
// 旧形式（宛先・トークンが平文）は、トークンで仮登録を引いて DB の宛先へ送る（旧ペイロードの宛先は使わない）。
func handleRegistrationEmail(email UserEmailDeliverer) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p RegistrationEmailPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("decode payload: %v: %w", err, asynq.SkipRetry)
		}
		token := ""
		if p.Sealed == "" {
			var legacy legacyUserEmailPayload
			if err := json.Unmarshal(t.Payload(), &legacy); err != nil {
				return fmt.Errorf("decode legacy payload: %v: %w", err, asynq.SkipRetry)
			}
			if legacy.Token == "" {
				log.Printf("[queue] legacy email job without token discarded type=%s", TaskEmailRegistration)
				return nil
			}
			log.Printf("[queue] legacy email job type=%s", TaskEmailRegistration)
			token = legacy.Token
		} else {
			var err error
			token, err = unseal(p.Sealed, registrationEmailAAD())
			if err != nil {
				return fmt.Errorf("unseal registration: %v: %w", err, asynq.SkipRetry)
			}
		}
		if err := email.DeliverRegistrationEmail(ctx, token); err != nil {
			return fmt.Errorf("send registration: %s", logsafe.RedactEmails(err.Error()))
		}
		return nil
	}
}

// handleCompanyEmail は壊れた・復号できない（別のジョブから付け替えた）ペイロードを再試行しない（何度やっても直らない）。
// 返すエラーは asynq の ErrorMsg（Redis）とログに残るので、ID だけを載せ、送信エラー文中のメールアドレスは伏せる。
func handleCompanyEmail(taskType string, deliver func(ctx context.Context, companyUserID uint, token string) error) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p CompanyEmailPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("decode payload: %v: %w", err, asynq.SkipRetry)
		}
		token, err := unseal(p.Sealed, companyEmailAAD(taskType, p.CompanyUserID))
		if err != nil {
			return fmt.Errorf("unseal company_user_id=%d: %v: %w", p.CompanyUserID, err, asynq.SkipRetry)
		}
		if err := deliver(ctx, p.CompanyUserID, token); err != nil {
			return fmt.Errorf("send company_user_id=%d: %s", p.CompanyUserID, logsafe.RedactEmails(err.Error()))
		}
		return nil
	}
}

func handleScoutOffer(scout ScoutOfferDeliverer) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p ScoutOfferPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("decode payload: %v: %w", err, asynq.SkipRetry)
		}
		message, err := unseal(p.Sealed, scoutOfferAAD(p.ScoutID, p.UserID))
		if err != nil {
			return fmt.Errorf("unseal scout_id=%d: %v: %w", p.ScoutID, err, asynq.SkipRetry)
		}
		if err := scout.DeliverScoutOffer(ctx, p.ScoutID, p.UserID, message); err != nil {
			return fmt.Errorf("send scout_id=%d: %s", p.ScoutID, logsafe.RedactEmails(err.Error()))
		}
		return nil
	}
}

func handleInterviewReport(interview InterviewReportGenerator) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p InterviewReportPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("decode payload: %w", err)
		}
		if interview == nil {
			return fmt.Errorf("interview report generator is nil")
		}
		return interview.GenerateReportForSession(ctx, p.SessionID)
	}
}

func handleDiagnosisQuality(diagnosis DiagnosisQualityRunner) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p DiagnosisQualityPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("decode payload: %w", err)
		}
		if diagnosis == nil {
			return fmt.Errorf("diagnosis quality runner is nil")
		}
		return diagnosis.RunDiagnosisQuality(ctx, p.UserID, p.SessionID)
	}
}

// handleMatchingRecalc はエラーを返せば asynq がリトライし、使い切ると archived（DLQ）に残る。
func handleMatchingRecalc(m MatchingRecalculator, qc *Client) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p MatchingRecalcPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			// 壊れたペイロードは何度やっても直らないのでリトライしない。
			return fmt.Errorf("decode payload: %v: %w", err, asynq.SkipRetry)
		}
		if m == nil {
			return fmt.Errorf("matching recalculator is nil")
		}
		if err := m.RecalculateMatching(ctx, p.UserID, p.OrganizationID, p.SessionID); err != nil {
			return err
		}
		if qc == nil {
			return nil
		}
		pending, err := qc.ConsumeMatchingRecalcPending(p.UserID, p.OrganizationID, p.SessionID)
		if err != nil {
			return err
		}
		if pending {
			qc.scheduleMatchingRecalcAfterActive(p.UserID, p.OrganizationID, p.SessionID)
		}
		return nil
	}
}
