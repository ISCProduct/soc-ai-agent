package mocks

import (
	"Backend/internal/models"
	"Backend/internal/services/interview"
	"context"

	"github.com/stretchr/testify/mock"
)

type InterviewServiceMock struct {
	mock.Mock
}

func (m *InterviewServiceMock) CreateSession(userID uint, language string, interviewerGender string) (*interview.InterviewSessionResponse, error) {
	args := m.Called(userID, language, interviewerGender)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.InterviewSessionResponse), args.Error(1)
}

func (m *InterviewServiceMock) StartSession(userID uint, sessionID uint) (*interview.InterviewSessionResponse, error) {
	args := m.Called(userID, sessionID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.InterviewSessionResponse), args.Error(1)
}

func (m *InterviewServiceMock) FinishSession(userID uint, sessionID uint) (*interview.InterviewSessionResponse, error) {
	args := m.Called(userID, sessionID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.InterviewSessionResponse), args.Error(1)
}

func (m *InterviewServiceMock) ListSessions(userID uint, limit int, offset int) ([]interview.InterviewSessionResponse, int64, error) {
	args := m.Called(userID, limit, offset)
	return args.Get(0).([]interview.InterviewSessionResponse), args.Get(1).(int64), args.Error(2)
}

func (m *InterviewServiceMock) ListSessionsForOwner(userID, companyID uint, limit int, offset int) ([]interview.InterviewSessionResponse, int64, error) {
	args := m.Called(userID, companyID, limit, offset)
	return args.Get(0).([]interview.InterviewSessionResponse), args.Get(1).(int64), args.Error(2)
}

func (m *InterviewServiceMock) GetSessionDetail(userID uint, sessionID uint) (*interview.InterviewDetailResponse, error) {
	args := m.Called(userID, sessionID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.InterviewDetailResponse), args.Error(1)
}

func (m *InterviewServiceMock) GetReport(userID uint, sessionID uint) (*models.InterviewReport, error) {
	args := m.Called(userID, sessionID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.InterviewReport), args.Error(1)
}

func (m *InterviewServiceMock) GetPhraseSuggestions(ctx context.Context, userID uint, sessionID uint) ([]interview.PhraseSuggestion, error) {
	args := m.Called(ctx, userID, sessionID)
	return args.Get(0).([]interview.PhraseSuggestion), args.Error(1)
}

func (m *InterviewServiceMock) GetTrend(userID uint, limit int) ([]interview.InterviewTrendPoint, error) {
	args := m.Called(userID, limit)
	return args.Get(0).([]interview.InterviewTrendPoint), args.Error(1)
}

func (m *InterviewServiceMock) CompareAxes(userID, baseSessionID, targetSessionID uint) (*interview.AxisComparison, error) {
	args := m.Called(userID, baseSessionID, targetSessionID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.AxisComparison), args.Error(1)
}

func (m *InterviewServiceMock) SendReportEmail(userID, sessionID uint) error {
	return m.Called(userID, sessionID).Error(0)
}

func (m *InterviewServiceMock) SaveUtterance(userID uint, sessionID uint, role string, text string, clientUtteranceID string) error {
	return m.Called(userID, sessionID, role, text, clientUtteranceID).Error(0)
}

func (m *InterviewServiceMock) RegenerateReport(userID uint, sessionID uint) (bool, error) {
	args := m.Called(userID, sessionID)
	return args.Bool(0), args.Error(1)
}

func (m *InterviewServiceMock) EnsureSessionOwnership(userID uint, sessionID uint) error {
	return m.Called(userID, sessionID).Error(0)
}

func (m *InterviewServiceMock) CreateRealtimeToken(ctx context.Context, userID uint, sessionID uint) (string, error) {
	args := m.Called(ctx, userID, sessionID)
	return args.String(0), args.Error(1)
}

func (m *InterviewServiceMock) CreateRealtimeCall(ctx context.Context, userID uint, sessionID uint, in interview.RealtimeCallInput) (string, error) {
	args := m.Called(ctx, userID, sessionID, in)
	return args.String(0), args.Error(1)
}

func (m *InterviewServiceMock) SaveRealtimeUtterance(ctx context.Context, userID, sessionID uint, role, text, clientUtteranceID string, in interview.RealtimeCallInput) (*interview.RealtimeUtteranceResult, error) {
	args := m.Called(ctx, userID, sessionID, role, text, clientUtteranceID, in)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.RealtimeUtteranceResult), args.Error(1)
}

func (m *InterviewServiceMock) Turn(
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
) (*interview.TurnResult, error) {
	args := m.Called(ctx, userID, sessionID, audioData, answerText,
		companyName, companyReading, companyReadingResolved, position, companyInfo, companyType, companyID,
		turnCount, remainingSeconds, questionIndex, totalQuestions, questionElapsedSeconds, questionDurationSeconds)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.TurnResult), args.Error(1)
}

func (m *InterviewServiceMock) StartTurn(
	ctx context.Context,
	userID uint,
	sessionID uint,
	companyName, companyReading, position, companyInfo, companyType string,
	companyID uint,
	questionIndex, totalQuestions, questionElapsedSeconds, questionDurationSeconds int,
) (*interview.TurnResult, error) {
	args := m.Called(ctx, userID, sessionID,
		companyName, companyReading, position, companyInfo, companyType, companyID,
		questionIndex, totalQuestions, questionElapsedSeconds, questionDurationSeconds)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*interview.TurnResult), args.Error(1)
}
