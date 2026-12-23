package admin

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/auth"
	"Backend/internal/services/companyportal"
	"Backend/internal/services/costs"
	"Backend/internal/services/interview"
	"Backend/internal/services/school"
	"Backend/internal/services/shared"
	"Backend/internal/services/storage"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// VideoURLSigner は録画の署名付き URL を発行する。テストで fake を差し込めるよう、
// VideoURL が使う2つだけに絞っている（SOCAIAGENT-916）。
type VideoURLSigner interface {
	PresignGetURL(ctx context.Context, key string, expires time.Duration) (string, error)
	PresignDownloadURL(ctx context.Context, key, fileName string, expires time.Duration) (string, error)
}

// AdminInterviewController provides admin endpoints for viewing interview sessions and videos.
type AdminInterviewController struct {
	interviewService    *interview.InterviewService
	videoRepo           repository.InterviewVideoRepository
	s3Service           VideoURLSigner
	companyQuestionRepo repository.InterviewCompanyQuestionRepository
	companyRepo         repository.CompanyRepository
	openaiClient        *openai.Client
	access              auth.UserAccessGuard
	userRepo            repository.UserRepository
	sessionRepo         repository.InterviewSessionRepository
	schools             *school.SchoolService
	aiBudget            costs.AIBudgetStatusProvider
}

func NewAdminInterviewController(
	interviewService *interview.InterviewService,
	videoRepo repository.InterviewVideoRepository,
	s3Service *storage.S3UploadService,
) *AdminInterviewController {
	c := &AdminInterviewController{
		interviewService: interviewService,
		videoRepo:        videoRepo,
	}
	// nil のポインタをそのまま interface に入れると nil 判定をすり抜けるので、非 nil のときだけ入れる。
	if s3Service != nil {
		c.s3Service = s3Service
	}
	return c
}

// SetVideoURLSigner は署名付き URL の発行元を差し替える（テスト用）。
func (c *AdminInterviewController) SetVideoURLSigner(s VideoURLSigner) {
	c.s3Service = s
}

// SetCompanyQuestionRepo 企業別質問リポジトリを注入する
func (c *AdminInterviewController) SetCompanyQuestionRepo(r repository.InterviewCompanyQuestionRepository) {
	c.companyQuestionRepo = r
}

// SetCompanyRepo 企業リポジトリを注入する
func (c *AdminInterviewController) SetCompanyRepo(r repository.CompanyRepository) {
	c.companyRepo = r
}

// SetSchoolAccess は担当校スコープの検証に使うリポジトリ/サービスを設定する(#982)
func (c *AdminInterviewController) SetSchoolAccess(userRepo repository.UserRepository, sessionRepo repository.InterviewSessionRepository, schools *school.SchoolService) {
	c.userRepo = userRepo
	c.sessionRepo = sessionRepo
	c.schools = schools
}

// ensureSchoolAccessForUser は動画/セッションの所有ユーザーをロードし、共有ヘルパーで
// 呼び出し元admin(担当校制限がある場合)の担当校に属するかを検証する。
func (c *AdminInterviewController) ensureSchoolAccessForUser(ctx echo.Context, ownerUserID uint) error {
	if c.userRepo == nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "school access check is not configured")
	}
	owner, err := c.userRepo.GetUserByID(ownerUserID)
	if err != nil {
		// 見つからないときは (nil, nil) が返るので、err は DB 障害。404 にせず 500 にする（SOCAIAGENT-967）
		return httpapi.InternalError(err)
	}
	if owner == nil {
		return echo.NewHTTPError(http.StatusNotFound, "user not found")
	}
	return httpapi.EnsureAdminSchoolAccessForUser(ctx, c.schools, owner.OrganizationID, owner.SchoolID)
}

// SetOpenAIClient OpenAIクライアントを注入する
func (c *AdminInterviewController) SetOpenAIClient(client *openai.Client) {
	c.openaiClient = client
}

// SetAIBudget は面接質問の AI 生成に使う予算判定を注入する。
func (c *AdminInterviewController) SetAIBudget(p costs.AIBudgetStatusProvider) {
	c.aiBudget = p
}

// SetUserAccessGuard 退会済みユーザーの動画閲覧を遮断するために注入する
func (c *AdminInterviewController) SetUserAccessGuard(guard auth.UserAccessGuard) {
	c.access = guard
}

// ListCompanyQuestions GET /api/admin/companies/:id/interview-questions
func (c *AdminInterviewController) ListCompanyQuestions(ctx echo.Context) error {
	if c.companyQuestionRepo == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "not configured")
	}
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}
	qs, err := c.companyQuestionRepo.FindByCompanyID(companyID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"questions": qs})
}

// CreateCompanyQuestion POST /api/admin/companies/:id/interview-questions
func (c *AdminInterviewController) CreateCompanyQuestion(ctx echo.Context) error {
	if c.companyQuestionRepo == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "not configured")
	}
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}
	var req struct {
		Position         string `json:"position"`
		Category         string `json:"category"`
		QuestionText     string `json:"question_text"`
		Priority         int    `json:"priority"`
		IsRequired       bool   `json:"is_required"`
		EvaluationIntent string `json:"evaluation_intent"`
	}
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	req.Position = strings.TrimSpace(req.Position)
	req.Category = strings.TrimSpace(req.Category)
	req.QuestionText = strings.TrimSpace(req.QuestionText)
	if req.Category == "" || req.QuestionText == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "category and question_text are required")
	}
	intent, err := normalizeEvaluationIntent(req.EvaluationIntent)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	q := &models.InterviewCompanyQuestion{
		CompanyID:        companyID,
		Position:         req.Position,
		Category:         req.Category,
		QuestionText:     req.QuestionText,
		Priority:         req.Priority,
		IsRequired:       req.IsRequired,
		EvaluationIntent: intent,
	}
	if err := validateCompanyQuestion(q); err != nil {
		return err
	}
	existing, err := c.companyQuestionRepo.FindByCompanyID(companyID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if err := companyportal.ValidateInterviewQuestionCount(len(existing)); err != nil {
		return companyQuestionValidationError(err)
	}
	if err := c.companyQuestionRepo.Create(q); err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusCreated, q)
}

// UpdateCompanyQuestion PUT /api/admin/companies/:id/interview-questions/:qid
func (c *AdminInterviewController) UpdateCompanyQuestion(ctx echo.Context) error {
	if c.companyQuestionRepo == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "not configured")
	}
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}
	qID, err := httpapi.UintParam(ctx, "qid")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid question ID")
	}
	q, err := c.companyQuestionRepo.FindByID(qID)
	if err != nil || q == nil || q.CompanyID != companyID {
		return echo.NewHTTPError(http.StatusNotFound, "Question not found")
	}
	var req struct {
		Position         *string `json:"position"`
		Category         *string `json:"category"`
		QuestionText     *string `json:"question_text"`
		Priority         *int    `json:"priority"`
		IsRequired       *bool   `json:"is_required"`
		EvaluationIntent *string `json:"evaluation_intent"`
	}
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.Position != nil {
		q.Position = strings.TrimSpace(*req.Position)
	}
	if req.Category != nil {
		category := strings.TrimSpace(*req.Category)
		if category == "" {
			return echo.NewHTTPError(http.StatusBadRequest, "category must not be empty")
		}
		q.Category = category
	}
	if req.QuestionText != nil {
		questionText := strings.TrimSpace(*req.QuestionText)
		if questionText == "" {
			return echo.NewHTTPError(http.StatusBadRequest, "question_text must not be empty")
		}
		q.QuestionText = questionText
	}
	if req.Priority != nil {
		q.Priority = *req.Priority
	}
	if req.IsRequired != nil {
		q.IsRequired = *req.IsRequired
	}
	if req.EvaluationIntent != nil {
		intent, err := normalizeEvaluationIntent(*req.EvaluationIntent)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, err.Error())
		}
		q.EvaluationIntent = intent
	}
	if err := validateCompanyQuestion(q); err != nil {
		return err
	}
	if err := c.companyQuestionRepo.Update(q); err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, q)
}

// validateCompanyQuestion は企業ポータルと同じ制約（文字数・優先度）を管理者経路にも適用する。
// 同じテーブルを両方の経路で操作するので、片方だけ緩いと制約が破れる。
func validateCompanyQuestion(q *models.InterviewCompanyQuestion) error {
	input := companyportal.InterviewQuestionInput{
		Position:     q.Position,
		Category:     q.Category,
		QuestionText: q.QuestionText,
		Priority:     q.Priority,
		IsRequired:   q.IsRequired,
	}
	if err := input.Validate(); err != nil {
		return companyQuestionValidationError(err)
	}
	return nil
}

func companyQuestionValidationError(err error) error {
	var validationErr *shared.ValidationError
	if errors.As(err, &validationErr) {
		return echo.NewHTTPError(http.StatusBadRequest, validationErr.Message)
	}
	return httpapi.InternalError(err)
}

// DeleteCompanyQuestion DELETE /api/admin/companies/:id/interview-questions/:qid
func (c *AdminInterviewController) DeleteCompanyQuestion(ctx echo.Context) error {
	if c.companyQuestionRepo == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "not configured")
	}
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}
	qID, err := httpapi.UintParam(ctx, "qid")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid question ID")
	}
	q, err := c.companyQuestionRepo.FindByID(qID)
	if err != nil || q == nil || q.CompanyID != companyID {
		return echo.NewHTTPError(http.StatusNotFound, "Question not found")
	}
	if err := c.companyQuestionRepo.Delete(qID); err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.NoContent(http.StatusNoContent)
}

// GenerateCompanyQuestions POST /api/admin/companies/:id/interview-questions/generate
// 企業情報・求人情報をもとにAIが面接質問候補を生成して返す（DBには保存しない）。
func (c *AdminInterviewController) GenerateCompanyQuestions(ctx echo.Context) error {
	if c.companyRepo == nil || c.openaiClient == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "not configured")
	}
	companyID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}

	company, err := c.companyRepo.FindByID(companyID)
	if err != nil || company == nil {
		return echo.NewHTTPError(http.StatusNotFound, "Company not found")
	}

	positions, _ := c.companyRepo.FindJobPositionsByCompany(companyID)

	reqCtx, cancel := context.WithTimeout(ctx.Request().Context(), 60*time.Second)
	defer cancel()

	// 静的シークレットでの呼び出し（利用者なし）は予算の対象外。ほかの AI ルートの予算判定と同じ扱い。
	if userID, ok := middleware.AdminUserIDFromContext(reqCtx); ok {
		if err := costs.CheckUserAIBudget(reqCtx, c.aiBudget, userID); err != nil {
			if errors.Is(err, usagectx.ErrAIBudgetExceeded) {
				return httpapi.AIBudgetExceeded(ctx)
			}
			httpapi.LogError(err)
			return httpapi.AIBudgetUnavailable()
		}
	}

	questions, err := c.generateQuestionsWithAI(reqCtx, company, positions)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, fmt.Sprintf("AI生成失敗: %v", err))
	}

	// DBには保存せず候補として返す
	return ctx.JSON(http.StatusOK, map[string]any{
		"questions": questions,
		"total":     len(questions),
	})
}

// GeneratedQuestion はAI生成の質問候補（IDなし）。
type GeneratedQuestion struct {
	Category         string `json:"category"`
	Position         string `json:"position"`
	QuestionText     string `json:"question_text"`
	Priority         int    `json:"priority"`
	IsRequired       bool   `json:"is_required"`
	EvaluationIntent string `json:"evaluation_intent"`
}

// generateQuestionsWithAI は企業情報をもとにAIで面接質問を生成する。
func (c *AdminInterviewController) generateQuestionsWithAI(ctx context.Context, company *models.Company, positions []models.CompanyJobPosition) ([]*GeneratedQuestion, error) {
	positionSummary := buildPositionSummaryForInterview(positions)

	systemPrompt := `あなたは採用面接の専門家です。企業情報をもとに、その企業の面接で聞かれそうな質問を生成してください。
以下のJSON配列形式のみで回答してください（説明文は不要）。`

	// 企業情報・求人情報は非信頼テキストとして囲む（#1600）。
	// ゲスト投稿（無認証）や AI 取得パイプライン（Web 由来）で入った文面がそのまま
	// ここへ来る。生成された質問は interview_company_questions へ保存され、
	// 面接官の system プロンプトの【必須質問】として再投入されるため、
	// ここで仕込まれた指示文は2ホップで面接へ届く。
	companyFacts := shared.WrapUntrustedText(fmt.Sprintf(`企業名: %s
業種: %s
企業文化: %s
主要事業: %s
技術スタック: %s
求人情報: %s`,
		company.Name,
		company.Industry,
		company.Culture,
		company.MainBusiness,
		company.TechStack,
		positionSummary,
	), "企業情報")

	userPrompt := fmt.Sprintf(`%s

この企業の面接で聞かれそうな質問を10〜15件生成してください。
カテゴリは「志望動機」「職務経験」「技術」「カルチャーフィット」「強み・弱み」「キャリアビジョン」「その他」から選んでください。
JSON配列形式のみで回答（説明文不要）:
[
  {
    "category": "カテゴリ名",
    "position": "対象職種（全職種共通なら空文字）",
    "question_text": "質問文",
    "priority": 優先度（0〜9の整数、小さいほど重要）,
    "is_required": true or false,
    "evaluation_intent": "この質問で評価したい観点（100字以内。例: 困難に直面したときの粘り強さ）"
  }
]`, companyFacts)

	// 送るのは企業情報だけで学生の文章を含まないので、学生由来の機能名でもガードを明示的に外す（SOCAIAGENT-697）。
	ctx = usagectx.WithFeature(openai.WithoutInputGuard(ctx), usagectx.FeatureInterviewReport)
	jsonStr, err := c.openaiClient.ChatCompletionJSON(ctx, systemPrompt, userPrompt, 0.7, 2000)
	if err != nil {
		return nil, err
	}

	start := strings.Index(jsonStr, "[")
	end := strings.LastIndex(jsonStr, "]")
	if start == -1 || end == -1 || end <= start {
		return nil, fmt.Errorf("JSONの配列が見つかりません")
	}

	var raw []struct {
		Category         string `json:"category"`
		Position         string `json:"position"`
		QuestionText     string `json:"question_text"`
		Priority         int    `json:"priority"`
		IsRequired       bool   `json:"is_required"`
		EvaluationIntent string `json:"evaluation_intent"`
	}
	if err := json.Unmarshal([]byte(jsonStr[start:end+1]), &raw); err != nil {
		return nil, fmt.Errorf("JSONパース失敗: %w", err)
	}

	validCategories := map[string]bool{
		"志望動機": true, "職務経験": true, "技術": true,
		"カルチャーフィット": true, "強み・弱み": true, "キャリアビジョン": true, "その他": true,
	}

	result := make([]*GeneratedQuestion, 0, len(raw))
	for _, r := range raw {
		cat := strings.TrimSpace(r.Category)
		if !validCategories[cat] {
			cat = "その他"
		}
		qt := strings.TrimSpace(r.QuestionText)
		if qt == "" {
			continue
		}
		result = append(result, &GeneratedQuestion{
			Category:         cat,
			Position:         strings.TrimSpace(r.Position),
			QuestionText:     qt,
			Priority:         r.Priority,
			IsRequired:       r.IsRequired,
			EvaluationIntent: clipEvaluationIntent(r.EvaluationIntent),
		})
	}
	return result, nil
}

func buildPositionSummaryForInterview(positions []models.CompanyJobPosition) string {
	if len(positions) == 0 {
		return "（求人情報なし）"
	}
	var sb strings.Builder
	for _, p := range positions {
		fmt.Fprintf(&sb, "・%s（%s）\n", p.Title, p.EmploymentType)
	}
	return sb.String()
}

// ListSessions handles GET /api/admin/interviews
// Returns all interview sessions with pagination.
func (c *AdminInterviewController) ListSessions(ctx echo.Context) error {
	page, err := httpapi.PageQuery(ctx, "page", 1)
	if err != nil {
		return err
	}
	limit := httpapi.LimitQuery(ctx, "limit", 20)
	offset := (page - 1) * limit
	schoolID, err := httpapi.AdminSchoolFilter(ctx)
	if err != nil {
		return err
	}

	var companyID *uint
	if raw := ctx.QueryParam("company_id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid company_id")
		}
		v := uint(id)
		companyID = &v
	}

	q, err := httpapi.NameQuery(ctx, "q")
	if err != nil {
		return err
	}
	sessions, total, err := c.interviewService.ListAllSessionsAdmin(limit, offset, schoolID, companyID, q)
	if err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"sessions": sessions,
		"total":    total,
		"page":     page,
		"limit":    limit,
	})
}

// ListVideos handles GET /api/admin/interviews/:id/videos
func (c *AdminInterviewController) ListVideos(ctx echo.Context) error {
	sessionID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid session ID")
	}

	if c.sessionRepo == nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "school access check is not configured")
	}
	session, err := c.sessionRepo.FindByID(uint(sessionID))
	if err != nil {
		// 存在しないときだけ 404。DB 障害は 500（SOCAIAGENT-967）
		return httpapi.NotFoundOrInternal(err, "session not found")
	}
	if session == nil {
		return echo.NewHTTPError(http.StatusNotFound, "session not found")
	}
	if err := c.ensureSchoolAccessForUser(ctx, session.UserID); err != nil {
		return err
	}

	videos, err := c.videoRepo.FindBySessionID(ctx.Request().Context(), uint(sessionID))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch videos")
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"videos": videos,
	})
}

// ShadowScore は管理者だけが、LLM の採点とローカル採点の並びを見る。
// 学生向けの API には出さない。担当校の外は拒否する。
func (c *AdminInterviewController) ShadowScore(ctx echo.Context) error {
	sessionID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid session ID")
	}
	if c.sessionRepo == nil || c.interviewService == nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "school access check is not configured")
	}
	session, err := c.sessionRepo.FindByID(uint(sessionID))
	if err != nil {
		// 存在しないときだけ 404。DB 障害は 500（SOCAIAGENT-967）
		return httpapi.NotFoundOrInternal(err, "session not found")
	}
	if session == nil {
		return echo.NewHTTPError(http.StatusNotFound, "session not found")
	}
	if err := c.ensureSchoolAccessForUser(ctx, session.UserID); err != nil {
		return err
	}
	view, err := c.interviewService.ShadowComparison(ctx.Request().Context(), uint(sessionID))
	if errors.Is(err, repository.ErrNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "シャドー採点はありません")
	}
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch shadow score")
	}
	return ctx.JSON(http.StatusOK, view)
}

// VideoURL handles GET /api/admin/interviews/videos/:video_id/url
// Returns a presigned S3 URL valid for 15 minutes.
// download=1 のときは保存用（attachment）の URL を返す（SOCAIAGENT-916）。
func (c *AdminInterviewController) VideoURL(ctx echo.Context) error {
	videoID, err := strconv.ParseUint(ctx.Param("video_id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid video ID")
	}

	video, err := c.videoRepo.FindByID(ctx.Request().Context(), uint(videoID))
	if err != nil || video == nil {
		return echo.NewHTTPError(http.StatusNotFound, "Video not found")
	}

	if err := c.ensureSchoolAccessForUser(ctx, video.UserID); err != nil {
		return err
	}

	if video.Status != "done" || video.DriveFileID == "" {
		return echo.NewHTTPError(http.StatusUnprocessableEntity, "Video is not available yet")
	}

	if c.access != nil {
		if err := c.access.EnsureActiveUser(video.UserID); err != nil {
			if errors.Is(err, auth.ErrAccountWithdrawn) {
				return echo.NewHTTPError(http.StatusForbidden, "account has been withdrawn")
			}
			return httpapi.InternalError(err)
		}
	}

	// 署名付き URL は期限付きで本人の権限に紐づくため、ブラウザ・中継にキャッシュさせない。
	ctx.Response().Header().Set("Cache-Control", "no-store")
	download := ctx.QueryParam("download") == "1"
	if c.s3Service == nil {
		if download {
			// 保存済みの生 URL は attachment にならず、非公開バケットでは 403 になるので DL には使わない。
			return echo.NewHTTPError(http.StatusServiceUnavailable, "録画の保存先が設定されていないため、ダウンロードできません")
		}
		// S3 未設定のローカル開発用に、再生だけは保存済み URL をそのまま返す。
		return ctx.JSON(http.StatusOK, map[string]string{
			"url":        video.DriveFileURL,
			"expires_at": "",
		})
	}

	expires := 15 * time.Minute
	var presignedURL string
	if download {
		presignedURL, err = c.s3Service.PresignDownloadURL(ctx.Request().Context(), video.DriveFileID, video.FileName, expires)
	} else {
		presignedURL, err = c.s3Service.PresignGetURL(ctx.Request().Context(), video.DriveFileID, expires)
	}
	if err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]string{
		"url":        presignedURL,
		"expires_at": time.Now().Add(expires).UTC().Format(time.RFC3339),
	})
}
