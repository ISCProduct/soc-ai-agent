package repository

import (
	"context"

	"Backend/internal/models"
)

// ChatMessageRepository はチャットメッセージの永続化インターフェース。
type ChatMessageRepository interface {
	Create(msg *models.ChatMessage) error
	// チャットメッセージの読み出しは必ず user_id でスコープする（#1156 多層防御）。
	// session_id だけで引く版は呼び出し元ゼロになったため削除した。
	// 復活させると「呼び出し側で所有者を比較する」前提に逆戻りする。
	FindBySessionIDForUser(sessionID string, userID uint) ([]models.ChatMessage, error)
	FindRecentBySessionIDForUser(sessionID string, userID uint, limit int) ([]models.ChatMessage, error)
	// ExistsBySessionIDForOtherUser は「他人がすでに使っているセッションID」を弾くための
	// 唯一の例外。意図的に user_id != ? で引く。
	ExistsBySessionIDForOtherUser(sessionID string, userID uint) (bool, error)
	FindByUserID(userID uint) ([]models.ChatMessage, error)
	GetUserSessions(userID uint) ([]models.ChatSession, error)
}

// AIGeneratedQuestionRepository はAI生成質問の永続化インターフェース。
type AIGeneratedQuestionRepository interface {
	Create(q *models.AIGeneratedQuestion) error
	FindBySessionID(sessionID string) ([]models.AIGeneratedQuestion, error)
	FindByUserAndSession(userID uint, sessionID string) ([]models.AIGeneratedQuestion, error)
	UpdateAnswer(id uint, answerText string, answerScore int) error
}

// PredefinedQuestionRepository は事前定義質問の永続化インターフェース。
type PredefinedQuestionRepository interface {
	FindActiveQuestions(targetLevel string, industryID *uint, jobCategoryID *uint, currentPhase string) ([]*models.PredefinedQuestion, error)
	FindByID(id uint) (*models.PredefinedQuestion, error)
	Create(question *models.PredefinedQuestion) error
	Update(question *models.PredefinedQuestion) error
	GetNextQuestion(askedQuestionIDs []uint, targetLevel string, industryID *uint, jobCategoryID *uint, prioritizeCategory string, currentPhase string) (*models.PredefinedQuestion, error)
}

// QuestionWeightRepository は質問重み設定の永続化インターフェース。
type QuestionWeightRepository interface {
	CheckDuplicate(question string, weightCategory string) (bool, error)
	Create(qw *models.QuestionWeight) error
	FindByID(id uint) (*models.QuestionWeight, error)
	FindActiveByCategory(category string) ([]models.QuestionWeight, error)
	GetRandomQuestion(industryID, jobCategoryID uint) (*models.QuestionWeight, error)
	GetRandomQuestionExcluding(industryID, jobCategoryID uint, excludeIDs []uint) (*models.QuestionWeight, error)
	GetRandomQuestionByCategory(category string, excludeIDs []uint) (*models.QuestionWeight, error)
}

// ConversationContextRepository は会話コンテキストの永続化インターフェース。
type ConversationContextRepository interface {
	GetBySessionID(sessionID string) (*models.ConversationContext, error)
	GetOrCreate(userID uint, sessionID string) (*models.ConversationContext, error)
	SetJobCategoryID(userID uint, sessionID string, jobCategoryID uint) error
	GetJobCategoryID(sessionID string) (uint, error)
	// SetDesiredLocation はチャットで伝えた希望勤務地を保存する（SOCAIAGENT-850。空は無視）。
	SetDesiredLocation(ctx context.Context, userID uint, sessionID string, location string) error
	// GetDesiredLocation はセッションの希望勤務地を返す（未設定は空）。
	GetDesiredLocation(ctx context.Context, sessionID string) (string, error)
	// SetIndustryIDs はチャットで伝えた希望分野（業界ID）を保存する（SOCAIAGENT-850。空は無視）。
	SetIndustryIDs(ctx context.Context, userID uint, sessionID string, industryIDs []uint) error
	// CapturePreferenceHints は自由記述と industry_id から勤務地・分野を初回だけ保存する（SOCAIAGENT-850）。
	CapturePreferenceHints(ctx context.Context, userID uint, sessionID, message string, industryID uint) error
	// SetConsultIntent は相談の意図をセッションに1回だけ保存する（既に保存済みなら上書きしない）。
	SetConsultIntent(userID uint, sessionID string, intent string) error
	// GetConsultIntent は保存した相談の意図を返す（未選択は空文字）。
	GetConsultIntent(sessionID string) (string, error)
	// SetSessionSummary はセッション単位で LLM による診断サマリを保存します。
	SetSessionSummary(userID uint, sessionID string, summary string) error
}

// SessionValidationRepository はセッション検証情報の永続化インターフェース。
type SessionValidationRepository interface {
	GetOrCreate(sessionID string) (*models.SessionValidation, error)
	ClaimSessionOwnership(sessionID string, userID uint) error
	IncrementInvalidCount(sessionID string) (*models.SessionValidation, error)
	ResetInvalidCount(sessionID string) error
	TerminateSession(sessionID string) error
	IsTerminated(sessionID string) (bool, error)
}
