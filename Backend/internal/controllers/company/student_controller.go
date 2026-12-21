package company

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/repositories"
	hrsvc "Backend/internal/services/hr"

	"github.com/labstack/echo/v4"
)

// studentSearchService / studentVisibleAnalysisService はテストで差し替えるための
// 狭いインターフェース（hr_student_analysis_controller.go と同じ方針）。
type studentSearchService interface {
	Search(ctx context.Context, companyID uint, f repositories.StudentSearchFilters) (*hrsvc.StudentSearchResult, error)
	SemanticSearch(ctx context.Context, companyID uint, query string, f repositories.StudentSearchFilters) (*hrsvc.StudentSearchResult, error)
	AddTag(companyID, companyUserID, userID uint, tagName string) error
	RemoveTag(companyID, tagID uint) error
	ListTagNames(companyID uint) ([]string, error)
	ListTagsForUser(companyID, userID uint) ([]hrsvc.StudentTagView, error)
	IdentityRevealed(companyID, userID uint) (bool, error)
}

type industryLister interface {
	ListActive() ([]repositories.IndustryOption, error)
}

type studentVisibleAnalysisService interface {
	GetAnalysisForVisibleStudent(companyID, targetUserID uint) (*hrsvc.StudentAnalysisResponse, error)
}

// CompanyStudentController は企業ポータルの学生検索・タグ管理（#1094）。
// 全エンドポイントが企業ポータルJWTの company_id でスコープされる。
type CompanyStudentController struct {
	search     studentSearchService
	analysis   studentVisibleAnalysisService
	industries industryLister
	// pseudonymKey は審査前の企業に見せる仮名を作る HMAC の鍵。空なら仮名を付けない。
	pseudonymKey []byte
}

// SetPseudonymKey は仮名を作る鍵を設定する。学生IDは小さな整数なので、鍵の無いハッシュだと
// 仮名から総当たりで学生IDを逆算できる。サーバーだけが知る値を用途名で区別して使う。
func (c *CompanyStudentController) SetPseudonymKey(secret string) {
	if secret == "" {
		c.pseudonymKey = nil
		return
	}
	c.pseudonymKey = []byte("company-student-pseudonym:" + secret)
}

// studentPseudonym は企業ごとに異なる学生の仮名を返す（例: 学生 K7Q2M）。
// 同じ企業・同じ学生なら毎回同じ。企業をまたいで突き合わせられないよう company_id を含める。
func (c *CompanyStudentController) studentPseudonym(companyID, userID uint) string {
	if len(c.pseudonymKey) == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, c.pseudonymKey)
	fmt.Fprintf(mac, "%d:%d", companyID, userID)
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(mac.Sum(nil))
	return "学生 " + code[:5]
}

// restrictForUnverified は審査前の企業向けに一覧を絞る。
// 氏名・学校名・顔写真は承諾前は元から空だが、念のためここでも消す。
// 学生IDも返さない（企業をまたいで同じ学生だと突き合わせられないようにする）。
func (c *CompanyStudentController) restrictForUnverified(companyID uint, result *hrsvc.StudentSearchResult) {
	result.Restricted = true
	for i := range result.Items {
		item := &result.Items[i]
		item.Pseudonym = c.studentPseudonym(companyID, item.UserID)
		item.UserID = 0
		item.Name = ""
		item.SchoolName = ""
		item.AvatarURL = ""
		item.Tags = []hrsvc.StudentTagView{}
		item.ScoutStatus = ""
	}
}

func NewCompanyStudentController(
	search studentSearchService,
	analysis studentVisibleAnalysisService,
	industries industryLister,
) *CompanyStudentController {
	return &CompanyStudentController{search: search, analysis: analysis, industries: industries}
}

// Industries GET /api/company-portal/industries
// 業界フィルタの選択肢。企業固有のデータは含まないため company_id によるスコープは不要。
func (c *CompanyStudentController) Industries(ctx echo.Context) error {
	if _, ok := echoCompanyID(ctx); !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	options, err := c.industries.ListActive()
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"items": options})
}

// echoCompanyID は認証済み企業ユーザーの所属 company_id を返す。
func echoCompanyID(c echo.Context) (uint, bool) {
	return middleware.CompanyIDFromContext(c.Request().Context())
}

func (c *CompanyStudentController) filtersFrom(ctx echo.Context) repositories.StudentSearchFilters {
	industryID, _ := strconv.ParseUint(ctx.QueryParam("industry_id"), 10, 64)
	return repositories.StudentSearchFilters{
		IndustryID: uint(industryID),
		Location:   ctx.QueryParam("location"),
		Skill:      ctx.QueryParam("skill"),
		Tag:        ctx.QueryParam("tag"),
		Limit:      httpapi.LimitQuery(ctx, "limit", 30),
		Offset:     httpapi.IntQuery(ctx, "offset", 0),
	}
}

// List GET /api/company-portal/students
func (c *CompanyStudentController) List(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	result, err := c.search.Search(ctx.Request().Context(), companyID, c.filtersFrom(ctx))
	if err != nil {
		return httpapi.InternalError(err)
	}
	if !middleware.CompanyVerifiedFromContext(ctx.Request().Context()) {
		c.restrictForUnverified(companyID, result)
	}
	return ctx.JSON(http.StatusOK, result)
}

type semanticSearchBody struct {
	Query string `json:"query"`
}

// SemanticSearch POST /api/company-portal/students/semantic-search
func (c *CompanyStudentController) SemanticSearch(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	var body semanticSearchBody
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	result, err := c.search.SemanticSearch(ctx.Request().Context(), companyID, body.Query, c.filtersFrom(ctx))
	if err != nil {
		return mapStudentSearchError(err)
	}
	return ctx.JSON(http.StatusOK, result)
}

// Detail GET /api/company-portal/students/:userID
// 学生の分析プロファイル（#1096）に自社タグを添えて返す。
func (c *CompanyStudentController) Detail(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	userID, err := httpapi.UintParam(ctx, "userID")
	if err != nil {
		return err
	}
	analysis, err := c.analysis.GetAnalysisForVisibleStudent(companyID, userID)
	if err != nil {
		return mapStudentSearchError(err)
	}
	revealed, err := c.search.IdentityRevealed(companyID, userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if analysis != nil && !revealed {
		analysis.Name = ""
	}
	tags, err := c.search.ListTagsForUser(companyID, userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"analysis":       analysis,
		"tags":           tags,
		"scout_accepted": revealed,
	})
}

type addTagBody struct {
	TagName string `json:"tag_name"`
}

// AddTag POST /api/company-portal/students/:userID/tags
func (c *CompanyStudentController) AddTag(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	companyUserID, ok := httpapi.CompanyUserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	userID, err := httpapi.UintParam(ctx, "userID")
	if err != nil {
		return err
	}
	var body addTagBody
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	if err := c.search.AddTag(companyID, companyUserID, userID, body.TagName); err != nil {
		return mapStudentSearchError(err)
	}
	tags, err := c.search.ListTagsForUser(companyID, userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusCreated, map[string]any{"tags": tags})
}

// RemoveTag DELETE /api/company-portal/students/:userID/tags/:tagID
func (c *CompanyStudentController) RemoveTag(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	tagID, err := httpapi.UintParam(ctx, "tagID")
	if err != nil {
		return err
	}
	if err := c.search.RemoveTag(companyID, tagID); err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.NoContent(http.StatusNoContent)
}

// ListTags GET /api/company-portal/tags
func (c *CompanyStudentController) ListTags(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	names, err := c.search.ListTagNames(companyID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"items": names})
}

func mapStudentSearchError(err error) error {
	switch {
	case errors.Is(err, hrsvc.ErrStudentNotVisible):
		return httpapi.NewAPIError(http.StatusNotFound, httpapi.ErrCodeNotFound, "学生が見つかりません")
	case errors.Is(err, hrsvc.ErrInvalidTagName), errors.Is(err, hrsvc.ErrEmptyQuery):
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "入力内容が不正です")
	case errors.Is(err, hrsvc.ErrSemanticSearchUnavailable):
		return httpapi.NewAPIError(http.StatusServiceUnavailable, httpapi.ErrCodeServiceUnavail, "セマンティック検索を利用できません")
	default:
		return httpapi.InternalError(err)
	}
}
