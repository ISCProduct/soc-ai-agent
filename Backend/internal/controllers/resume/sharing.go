package resume

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	resumesvc "Backend/internal/services/resume"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
)

const shareURLLifetime = 2 * time.Minute

type resumeShareStore interface {
	Documents(context.Context, uint) ([]models.ResumeDocument, error)
	List(context.Context, uint) ([]repositories.ResumeShareSummary, error)
	ActiveStudent(context.Context, uint) (bool, error)
	VisibleStudent(context.Context, uint, uint) (bool, error)
	Document(context.Context, uint, uint) (models.ResumeDocument, error)
	ApplicationStudent(context.Context, uint, uint) (uint, error)
	ApplicationStudentForConsent(context.Context, uint, uint) (uint, error)
	AcceptedScoutStudent(context.Context, uint, uint) (uint, error)
	StudentRelationship(context.Context, uint, uint) (bool, error)
	Create(context.Context, models.ResumeShare) (models.ResumeShare, error)
	Revoke(context.Context, uint, uint) error
	ForApplication(context.Context, uint, uint) (models.ResumeShare, error)
	ForStudent(context.Context, uint, uint) (models.ResumeShare, error)
	ForView(context.Context, uint, uint) (models.ResumeShare, error)
	View(context.Context, uint, uint, uint) (models.ResumeShare, error)
}

type ResumeShareController struct {
	store   resumeShareStore
	openPDF func(models.ResumeDocument) (*resumesvc.AnnotatedFile, error)
	signKey []byte
}

func NewResumeShareController(store resumeShareStore, svc *resumesvc.ResumeService, companySecret string) *ResumeShareController {
	// 認証トークンと署名付き PDF URL は別の鍵で署名する。
	key := hmac.New(sha256.New, []byte(companySecret))
	key.Write([]byte("resume-share-pdf-v1"))
	return &ResumeShareController{store: store, openPDF: svc.OpenSharePDF, signKey: key.Sum(nil)}
}

func forbiddenShare() error {
	return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "この履歴書へのアクセス権がありません")
}

func privateShare(ctx echo.Context) {
	ctx.Response().Header().Set("Cache-Control", "private, no-store")
}

func (c *ResumeShareController) student(ctx echo.Context) (uint, error) {
	privateShare(ctx)
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return 0, forbiddenShare()
	}
	active, err := c.store.ActiveStudent(ctx.Request().Context(), userID)
	if err != nil {
		return 0, httpapi.InternalError(err)
	}
	if !active {
		return 0, forbiddenShare()
	}
	return userID, nil
}

func (c *ResumeShareController) Documents(ctx echo.Context) error {
	userID, err := c.student(ctx)
	if err != nil {
		return err
	}
	docs, err := c.store.Documents(ctx.Request().Context(), userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	type option struct {
		ID        uint      `json:"id"`
		Filename  string    `json:"filename"`
		CreatedAt time.Time `json:"created_at"`
	}
	options := make([]option, 0, len(docs))
	for _, doc := range docs {
		options = append(options, option{ID: doc.ID, Filename: doc.OriginalFilename, CreatedAt: doc.CreatedAt})
	}
	return ctx.JSON(http.StatusOK, options)
}

func (c *ResumeShareController) List(ctx echo.Context) error {
	userID, err := c.student(ctx)
	if err != nil {
		return err
	}
	shares, err := c.store.List(ctx.Request().Context(), userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, shares)
}

func (c *ResumeShareController) Create(ctx echo.Context) error {
	userID, err := c.student(ctx)
	if err != nil {
		return err
	}
	var req struct {
		DocumentID    uint  `json:"resume_document_id"`
		CompanyID     uint  `json:"company_id"`
		ApplicationID *uint `json:"application_id"`
		ScoutID       *uint `json:"scout_id"`
	}
	if err := ctx.Bind(&req); err != nil || req.DocumentID == 0 || req.CompanyID == 0 ||
		(req.ApplicationID == nil) == (req.ScoutID == nil) ||
		(req.ApplicationID != nil && *req.ApplicationID == 0) || (req.ScoutID != nil && *req.ScoutID == 0) {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "共有するPDF・企業と、応募またはスカウトを指定してください")
	}
	requestCtx := ctx.Request().Context()
	doc, err := c.store.Document(requestCtx, userID, req.DocumentID)
	if errors.Is(err, repository.ErrNotFound) {
		return forbiddenShare()
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	if !resumesvc.IsShareablePDF(doc) {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "共有できる履歴書PDFを選んでください")
	}

	var studentID uint
	if req.ApplicationID != nil {
		studentID, err = c.store.ApplicationStudentForConsent(requestCtx, req.CompanyID, *req.ApplicationID)
	} else {
		studentID, err = c.store.AcceptedScoutStudent(requestCtx, req.CompanyID, *req.ScoutID)
	}
	if errors.Is(err, repository.ErrNotFound) || (err == nil && studentID != userID) {
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeConflict, "この企業への応募またはスカウト承諾を確認できません")
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	visible, err := c.store.VisibleStudent(requestCtx, req.CompanyID, userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if !visible {
		return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "公開設定がオフ、または企業をブロックしているため、履歴書を共有できません")
	}
	share, err := c.store.Create(requestCtx, models.ResumeShare{
		UserID: userID, ResumeDocumentID: req.DocumentID, CompanyID: req.CompanyID,
		ApplicationID: req.ApplicationID, ScoutID: req.ScoutID, SharedAt: time.Now().UTC(),
	})
	if err != nil {
		return httpapi.InternalError(err)
	}
	if share.ResumeDocumentID != req.DocumentID || share.RevokedAt != nil {
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeConflict, "この応募またはスカウトの共有は変更できません")
	}
	return ctx.JSON(http.StatusCreated, share)
}

func (c *ResumeShareController) Revoke(ctx echo.Context) error {
	userID, err := c.student(ctx)
	if err != nil {
		return err
	}
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	err = c.store.Revoke(ctx.Request().Context(), userID, id)
	if errors.Is(err, repository.ErrNotFound) {
		return forbiddenShare()
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.NoContent(http.StatusNoContent)
}

type sharePDFClaims struct {
	ShareID       uint `json:"sid"`
	CompanyID     uint `json:"cid"`
	CompanyUserID uint `json:"uid"`
	jwt.RegisteredClaims
}

type companyShareResponse struct {
	Shared bool   `json:"shared"`
	Reason string `json:"reason,omitempty"`
	URL    string `json:"url,omitempty"`
}

func (c *ResumeShareController) ForApplication(ctx echo.Context) error {
	return c.companyShare(ctx, true)
}
func (c *ResumeShareController) ForStudent(ctx echo.Context) error { return c.companyShare(ctx, false) }

func (c *ResumeShareController) companyShare(ctx echo.Context, application bool) error {
	privateShare(ctx)
	requestCtx := ctx.Request().Context()
	companyID, ok := middleware.CompanyIDFromContext(requestCtx)
	viewer, viewerOK := httpapi.CompanyUserID(ctx)
	if !ok || !viewerOK {
		return forbiddenShare()
	}
	param := "id"
	if !application {
		param = "userID"
	}
	id, err := httpapi.UintParam(ctx, param)
	if err != nil {
		return err
	}
	studentID := id
	if application {
		studentID, err = c.store.ApplicationStudent(requestCtx, companyID, id)
		if errors.Is(err, repository.ErrNotFound) {
			return forbiddenShare()
		}
		if err != nil {
			return httpapi.InternalError(err)
		}
	} else {
		related, err := c.store.StudentRelationship(requestCtx, companyID, id)
		if err != nil {
			return httpapi.InternalError(err)
		}
		if !related {
			return forbiddenShare()
		}
	}
	// 非公開の学生については、共有の有無も企業に返さない。
	visible, err := c.store.VisibleStudent(requestCtx, companyID, studentID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if !visible {
		return forbiddenShare()
	}

	var share models.ResumeShare
	if application {
		share, err = c.store.ForApplication(requestCtx, companyID, id)
	} else {
		share, err = c.store.ForStudent(requestCtx, companyID, studentID)
	}
	if errors.Is(err, repository.ErrNotFound) {
		return ctx.JSON(http.StatusOK, companyShareResponse{Reason: "not_shared"})
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	if share.UserID != studentID {
		return forbiddenShare()
	}
	if share.RevokedAt != nil {
		return ctx.JSON(http.StatusOK, companyShareResponse{Reason: "revoked"})
	}

	// URL発行でも、同じ応募・スカウトの現在の認可条件を照合する。
	_, err = c.store.ForView(requestCtx, companyID, share.ID)
	if errors.Is(err, repository.ErrNotFound) {
		return forbiddenShare()
	}
	if err != nil {
		return httpapi.InternalError(err)
	}

	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, sharePDFClaims{
		ShareID: share.ID, CompanyID: companyID, CompanyUserID: viewer,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(shareURLLifetime)),
		},
	}).SignedString(c.signKey)
	if err != nil {
		return httpapi.InternalError(err)
	}
	// フラグメントはアクセスログにも Referer にも送られない。PDFビューアから専用ヘッダーで渡す。
	return ctx.JSON(http.StatusOK, companyShareResponse{
		Shared: true, URL: "/api/company-portal/resume-pdf#" + token,
	})
}

func (c *ResumeShareController) PDF(ctx echo.Context) error {
	privateShare(ctx)
	requestCtx := ctx.Request().Context()
	companyID, ok := middleware.CompanyIDFromContext(requestCtx)
	viewer, viewerOK := httpapi.CompanyUserID(ctx)
	if !ok || !viewerOK {
		return forbiddenShare()
	}
	var claims sharePDFClaims
	_, err := jwt.ParseWithClaims(ctx.Request().Header.Get("X-Resume-View"), &claims, func(*jwt.Token) (any, error) {
		return c.signKey, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || claims.CompanyID != companyID || claims.CompanyUserID != viewer || claims.ShareID == 0 {
		return forbiddenShare()
	}
	share, err := c.store.ForView(requestCtx, companyID, claims.ShareID)
	if errors.Is(err, repository.ErrNotFound) {
		return forbiddenShare()
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	doc, err := c.store.Document(requestCtx, share.UserID, share.ResumeDocumentID)
	if errors.Is(err, repository.ErrNotFound) {
		return forbiddenShare()
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	file, err := c.openPDF(doc)
	if errors.Is(err, resumesvc.ErrDocumentFileNotReady) {
		return httpapi.NewAPIError(http.StatusNotFound, httpapi.ErrCodeNotFound, "共有されたPDFを読み込めません")
	}
	if err != nil {
		// ストレージエラーに保存パスやファイル名が含まれることがあるため返さない。
		log.Printf("resume_share: PDF open failed share_id=%d error_type=%T", share.ID, err)
		return httpapi.NewAPIError(http.StatusInternalServerError, httpapi.ErrCodeInternalError, "共有されたPDFを読み込めません")
	}
	defer func() { _ = file.CloseFunc() }()
	// PDFを開けた後、行ロック下で有効性を再確認して閲覧を記録する。
	if _, err := c.store.View(requestCtx, companyID, viewer, claims.ShareID); errors.Is(err, repository.ErrNotFound) {
		return forbiddenShare()
	} else if err != nil {
		return httpapi.InternalError(err)
	}
	ctx.Response().Header().Set("Content-Disposition", "inline")
	ctx.Response().Header().Set("X-Content-Type-Options", "nosniff")
	ctx.Response().Header().Set("Content-Length", strconv.FormatInt(file.Size, 10))
	return ctx.Stream(http.StatusOK, "application/pdf", file.Reader)
}
