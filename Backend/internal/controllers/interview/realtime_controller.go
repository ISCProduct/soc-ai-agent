package interview

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/openai"
	ifaces "Backend/internal/services/interfaces"
	interviewsvc "Backend/internal/services/interview"
	"Backend/internal/services/shared"
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

type RealtimeController struct {
	interviewService     ifaces.InterviewService
	realtimeUsageService ifaces.RealtimeUsageService
}

func NewRealtimeController(interviewService ifaces.InterviewService, realtimeUsageService ifaces.RealtimeUsageService) *RealtimeController {
	return &RealtimeController{interviewService: interviewService, realtimeUsageService: realtimeUsageService}
}

type realtimeTokenRequest struct {
	UserID      uint `json:"user_id"`
	InterviewID uint `json:"interview_id"`
}

type realtimeTokenResponse struct {
	ClientSecret string `json:"client_secret"`
}

// Token POST /api/realtime/token
func (c *RealtimeController) Token(ctx echo.Context) error {
	var req realtimeTokenRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.InterviewID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "interview_id is required")
	}
	// 誰として振る舞うかはトークンだけで決める。
	// ボディの user_id を信頼すると、CreateRealtimeToken 内の isAllowed が
	// actorID == ownerID で通るため、被害者のIDとセッションIDを両方指定するだけで
	// 他人の面接セッションの ephemeral key を発行できてしまう(IDOR)。
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized")
	}
	// 旧クライアントは user_id を送る。食い違いはクライアント側の不具合なので明示的に弾く。
	if req.UserID != 0 && req.UserID != userID {
		return echo.NewHTTPError(http.StatusForbidden, "forbidden")
	}
	secret, err := c.interviewService.CreateRealtimeToken(ctx.Request().Context(), userID, req.InterviewID)
	if err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, err.Error())
		}
		if strings.Contains(err.Error(), "realtime capacity exceeded") {
			return httpapi.CapacityFullError(ctx, "global")
		}
		// AI プロバイダ未設定・ローカル構成では 503 + 固定文言にする。
		// err.Error() をそのまま返すと OpenAI のエラー本文や内部設定が学生に見える(#1293)
		if errors.Is(err, openai.ErrAIUnavailable) {
			return echo.NewHTTPError(http.StatusServiceUnavailable, "現在AI機能を利用できません。しばらくしてから再度お試しください。")
		}
		if errors.Is(err, interviewsvc.ErrRealtimeExperimentOff) {
			return echo.NewHTTPError(http.StatusNotFound, "not found")
		}
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return ctx.JSON(http.StatusOK, realtimeTokenResponse{ClientSecret: secret})
}

type sessionInfoResponse struct {
	SessionMinutes     int  `json:"session_minutes"`
	RealtimeExperiment bool `json:"realtime_experiment"`
}

// SessionInfo GET /api/realtime/session-info
// ユーザー向けのセッション時間（分）を返す。コスト情報は含まない。
func (c *RealtimeController) SessionInfo(ctx echo.Context) error {
	minutes := 10
	if c.realtimeUsageService != nil {
		minutes = c.realtimeUsageService.SessionDurationMinutes()
	}
	return ctx.JSON(http.StatusOK, sessionInfoResponse{
		SessionMinutes:     minutes,
		RealtimeExperiment: shared.GetEnv("INTERVIEW_REALTIME_EXPERIMENT", "") == "true",
	})
}

type realtimeCallRequest struct {
	InterviewID     uint     `json:"interview_id"`
	SDP             string   `json:"sdp"`
	CompanyName     string   `json:"company_name"`
	CompanyReading  string   `json:"company_reading"`
	Position        string   `json:"position"`
	CompanyInfo     string   `json:"company_info"`
	CompanyType     string   `json:"company_type"`
	CompanyID       uint     `json:"company_id"`
	TotalQuestions  int      `json:"total_questions"`
	Stage           string   `json:"stage"`
	ResumeReference bool     `json:"resume_reference"`
	QuestionHints   []string `json:"question_hints"`
}

// Call POST /api/realtime/call
// ブラウザの SDP offer を受け、実験フラグがオンのときだけ OpenAI へ中継する。
func (c *RealtimeController) Call(ctx echo.Context) error {
	var req realtimeCallRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.InterviewID == 0 || strings.TrimSpace(req.SDP) == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "interview_id and sdp are required")
	}
	if len(req.SDP) > 64*1024 {
		return echo.NewHTTPError(http.StatusBadRequest, "sdp is too large")
	}
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized")
	}
	callCtx := interviewsvc.WithResumeReference(
		interviewsvc.WithInterviewStage(
			interviewsvc.WithCompanyQuestionHints(ctx.Request().Context(), req.QuestionHints),
			interviewsvc.ParseInterviewStage(req.Stage),
		),
		req.ResumeReference,
	)
	answer, err := c.interviewService.CreateRealtimeCall(callCtx, userID, req.InterviewID, interviewsvc.RealtimeCallInput{
		OfferSDP:       req.SDP,
		CompanyName:    req.CompanyName,
		CompanyReading: req.CompanyReading,
		Position:       req.Position,
		CompanyInfo:    req.CompanyInfo,
		CompanyType:    req.CompanyType,
		CompanyID:      req.CompanyID,
		TotalQuestions: req.TotalQuestions,
	})
	if err != nil {
		return realtimeCallError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]string{"sdp": answer})
}

type realtimeUtteranceRequest struct {
	Role              string `json:"role"`
	Text              string `json:"text"`
	ClientUtteranceID string `json:"client_utterance_id"`
	CompanyName       string `json:"company_name"`
	CompanyReading    string `json:"company_reading"`
	Position          string `json:"position"`
	CompanyInfo       string `json:"company_info"`
	CompanyType       string `json:"company_type"`
	CompanyID         uint   `json:"company_id"`
	TotalQuestions    int    `json:"total_questions"`
}

// Utterance POST /api/interviews/:id/realtime-utterance
func (c *RealtimeController) Utterance(ctx echo.Context) error {
	sessionID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid interview id")
	}
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized")
	}
	var req realtimeUtteranceRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	result, err := c.interviewService.SaveRealtimeUtterance(ctx.Request().Context(), userID, sessionID, req.Role, req.Text, req.ClientUtteranceID, interviewsvc.RealtimeCallInput{
		CompanyName:    req.CompanyName,
		CompanyReading: req.CompanyReading,
		Position:       req.Position,
		CompanyInfo:    req.CompanyInfo,
		CompanyType:    req.CompanyType,
		CompanyID:      req.CompanyID,
		TotalQuestions: req.TotalQuestions,
	})
	if err != nil {
		return realtimeCallError(err)
	}
	return ctx.JSON(http.StatusOK, result)
}

func realtimeCallError(err error) error {
	if errors.Is(err, interviewsvc.ErrRealtimeExperimentOff) {
		return echo.NewHTTPError(http.StatusNotFound, "not found")
	}
	if errors.Is(err, shared.ErrForbidden) {
		return echo.NewHTTPError(http.StatusForbidden, err.Error())
	}
	if strings.Contains(err.Error(), "realtime capacity exceeded") {
		return echo.NewHTTPError(http.StatusTooManyRequests, "realtime capacity exceeded")
	}
	if errors.Is(err, openai.ErrAIUnavailable) {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "現在AI機能を利用できません。しばらくしてから再度お試しください。")
	}
	return echo.NewHTTPError(http.StatusBadGateway, "面接の音声接続を開始できませんでした。")
}
