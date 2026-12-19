package resume

import (
	"Backend/internal/controllers/httpapi"
	"Backend/internal/services/interfaces"
	"Backend/internal/services/resume"
	"Backend/internal/services/shared"
	"errors"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
)

type ResumeController struct {
	resumeService interfaces.ResumeService
}

func NewResumeController(resumeService interfaces.ResumeService) *ResumeController {
	return &ResumeController{resumeService: resumeService}
}

// Status は認証中のユーザー自身の履歴書対応要否を返す(#1030)。
// 他人のIDは受け付けない(クエリを取らず、トークンのIDだけを使う)。
func (c *ResumeController) Status(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized")
	}
	status, err := c.resumeService.GetResumeStatus(userID)
	if err != nil {
		// 全ユーザーがホーム画面表示のたびに叩くため、DB劣化時は500が大量に出る。
		// 原因追跡の起点を残す(他ハンドラと同じ httpapi.InternalError を使う)。
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, status)
}

func (c *ResumeController) Upload(ctx echo.Context) error {
	if err := ctx.Request().ParseMultipartForm(32 << 20); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid form data")
	}

	userIDStr := ctx.FormValue("user_id")
	sessionID := ctx.FormValue("session_id")
	sourceType := ctx.FormValue("source_type")
	sourceURL := ctx.FormValue("source_url")

	if userIDStr == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "user_id is required")
	}
	userID, err := strconv.ParseUint(userIDStr, 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid user_id")
	}
	authenticatedID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "user_id is required")
	}
	if authenticatedID != uint(userID) {
		return echo.NewHTTPError(http.StatusForbidden, "forbidden")
	}

	var fileHeader *multipart.FileHeader
	file, header, err := ctx.Request().FormFile("file")
	if err == nil {
		file.Close()
		fileHeader = header
	}

	result, err := c.resumeService.Upload(uint(userID), sessionID, sourceType, sourceURL, fileHeader)
	if err != nil {
		var ve *shared.ValidationError
		if errors.As(err, &ve) {
			return echo.NewHTTPError(http.StatusUnprocessableEntity, ve.Message)
		}
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, result)
}

func (c *ResumeController) Review(ctx echo.Context) error {
	docIDStr := ctx.QueryParam("document_id")
	if docIDStr == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "document_id is required")
	}
	docID, err := strconv.ParseUint(docIDStr, 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid document_id")
	}
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "user_id is required")
	}
	if err := c.resumeService.EnsureDocumentOwner(uint(docID), userID); err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "forbidden")
		}
		return httpapi.InternalError(err)
	}

	var payload struct {
		CompanyName   string `json:"company_name"`
		CandidateType string `json:"candidate_type"`
		JobTitle      string `json:"job_title"`
	}
	if err := ctx.Bind(&payload); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	log.Printf(
		"resume_review: start document_id=%d company=%q job_title=%q candidate_type=%q",
		docID,
		payload.CompanyName,
		payload.JobTitle,
		payload.CandidateType,
	)

	review, items, findings, err := c.resumeService.ReviewDocument(ctx.Request().Context(), uint(docID), userID, payload.CompanyName, payload.JobTitle, payload.CandidateType)
	if err != nil {
		log.Printf("resume_review: failed document_id=%d err=%v", docID, err)
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "forbidden")
		}
		var ve *shared.ValidationError
		if errors.As(err, &ve) {
			return echo.NewHTTPError(http.StatusUnprocessableEntity, ve.Message)
		}
		return httpapi.InternalError(err)
	}
	// スコア無し（ルーブリック違反）のときは "none" と出す。0 と混ざると
	// ログから「採点できなかったレビュー」を数えられない（#1529）。
	scoreLog := "none"
	if review.Score != nil {
		scoreLog = strconv.Itoa(*review.Score)
	}
	log.Printf("resume_review: completed document_id=%d score=%s items=%d", docID, scoreLog, len(items))

	return ctx.JSON(http.StatusOK, map[string]any{
		"review":          review,
		"items":           items,
		"format_findings": findings,
	})
}

func (c *ResumeController) ReviewStream(ctx echo.Context) error {
	docIDStr := ctx.QueryParam("document_id")
	if docIDStr == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "document_id is required")
	}
	docID, err := strconv.ParseUint(docIDStr, 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid document_id")
	}
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "user_id is required")
	}
	if err := c.resumeService.EnsureDocumentOwner(uint(docID), userID); err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "forbidden")
		}
		return httpapi.InternalError(err)
	}

	var payload struct {
		CompanyName   string `json:"company_name"`
		CandidateType string `json:"candidate_type"`
		JobTitle      string `json:"job_title"`
	}
	if err := ctx.Bind(&payload); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	log.Printf(
		"resume_review_stream: start document_id=%d company=%q job_title=%q",
		docID, payload.CompanyName, payload.JobTitle,
	)

	w := ctx.Response().Writer
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	if err := c.resumeService.ReviewDocumentStream(ctx.Request().Context(), uint(docID), userID, payload.CompanyName, payload.JobTitle, payload.CandidateType, w); err != nil {
		log.Printf("resume_review_stream: error document_id=%d err=%v", docID, err)
	}
	return nil
}

func (c *ResumeController) Annotated(ctx echo.Context) error {
	return c.serveDocumentFile(ctx, func(documentID uint, userID uint) (*resume.AnnotatedFile, error) {
		return c.resumeService.OpenAnnotatedFile(documentID, userID)
	})
}

// Document は、レビュー画面が書類そのものを描くための、PDFに揃えた元の書類を返す。
// 注釈PDFと違い、指摘の強調は入っていない（画面が番号つきで重ねる）。
func (c *ResumeController) Document(ctx echo.Context) error {
	return c.serveDocumentFile(ctx, func(documentID uint, userID uint) (*resume.AnnotatedFile, error) {
		return c.resumeService.OpenNormalizedFile(documentID, userID)
	})
}

func (c *ResumeController) serveDocumentFile(ctx echo.Context, open func(documentID uint, requestingUserID uint) (*resume.AnnotatedFile, error)) error {
	docIDStr := ctx.QueryParam("document_id")
	if docIDStr == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "document_id is required")
	}
	docID, err := strconv.ParseUint(docIDStr, 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid document_id")
	}
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "user_id is required")
	}

	file, err := open(uint(docID), userID)
	if err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "forbidden")
		}
		// ファイルがまだ無いときだけ 404。DB・S3 の障害は 500 にして、内部の文言を返さない（SOCAIAGENT-967）
		if errors.Is(err, resume.ErrDocumentFileNotReady) {
			return echo.NewHTTPError(http.StatusNotFound, "file not ready")
		}
		return httpapi.InternalError(err)
	}
	if file.CloseFunc != nil {
		defer func() {
			if err := file.CloseFunc(); err != nil {
				log.Printf("[ResumeController] file close failed: %v", err)
			}
		}()
	}

	w := ctx.Response().Writer
	r := ctx.Request()
	w.Header().Set("Content-Type", file.ContentType)
	// 本人の書類なので、共有キャッシュに残さない
	w.Header().Set("Cache-Control", "private, no-store")
	if file.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(file.Size, 10))
	}
	http.ServeContent(w, r, file.Filename, time.Now(), file.Reader)
	return nil
}
