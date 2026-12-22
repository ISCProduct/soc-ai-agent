package interfaces

import (
	"Backend/internal/models"
	"Backend/internal/services/interview"
	"context"
)

type InterviewService interface {
	CreateSession(userID uint, language string, interviewerGender string) (*interview.InterviewSessionResponse, error)
	StartSession(userID uint, sessionID uint) (*interview.InterviewSessionResponse, error)
	FinishSession(userID uint, sessionID uint) (*interview.InterviewSessionResponse, error)
	ListSessions(userID uint, limit int, offset int) ([]interview.InterviewSessionResponse, int64, error)
	ListSessionsForOwner(userID, companyID uint, limit int, offset int) ([]interview.InterviewSessionResponse, int64, error)
	GetSessionDetail(userID uint, sessionID uint) (*interview.InterviewDetailResponse, error)
	GetReport(userID uint, sessionID uint) (*models.InterviewReport, error)
	GetPhraseSuggestions(ctx context.Context, userID uint, sessionID uint) ([]interview.PhraseSuggestion, error)
	GetTrend(userID uint, limit int) ([]interview.InterviewTrendPoint, error)
	CompareAxes(userID, baseSessionID, targetSessionID uint) (*interview.AxisComparison, error)
	SendReportEmail(userID, sessionID uint) error
	SaveUtterance(userID uint, sessionID uint, role string, text string, clientUtteranceID string) error
	RegenerateReport(userID uint, sessionID uint) (bool, error)
	EnsureSessionOwnership(userID uint, sessionID uint) error
	CreateRealtimeToken(ctx context.Context, userID uint, sessionID uint) (string, error)
	CreateRealtimeCall(ctx context.Context, userID uint, sessionID uint, in interview.RealtimeCallInput) (string, error)
	SaveRealtimeUtterance(ctx context.Context, userID, sessionID uint, role, text, clientUtteranceID string, in interview.RealtimeCallInput) (*interview.RealtimeUtteranceResult, error)
	Turn(
		ctx context.Context,
		userID uint,
		sessionID uint,
		audioData []byte,
		answerText string,
		companyName, companyReading string,
		companyReadingResolved bool,
		position, companyInfo, companyType string,
		companyID uint,
		turnCount, remainingSeconds, questionIndex, totalQuestions, questionElapsedSeconds, questionDurationSeconds int,
	) (*interview.TurnResult, error)
	StartTurn(
		ctx context.Context,
		userID uint,
		sessionID uint,
		companyName, companyReading, position, companyInfo, companyType string,
		companyID uint,
		questionIndex, totalQuestions, questionElapsedSeconds, questionDurationSeconds int,
	) (*interview.TurnResult, error)
}
