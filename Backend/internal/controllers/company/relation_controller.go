package company

import (
	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/config"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/ragclient"
	"Backend/internal/services/company"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
)

type CompanyRelationController struct {
	repo           repository.CompanyRelationQueryRepository
	openaiClient   *openai.Client
	validator      *company.CompanyValidationService
	correlationMap *company.CompanyCorrelationMapService
	hintGaps       hintGapRecorder
}

// maxHintGapNameRunes は記録する企業名の最大文字数。実在の企業名はこれより短い。
const maxHintGapNameRunes = 100

// hintGapRecorder は面接傾向を出せなかった企業を記録する（管理画面の一覧に出す）。
type hintGapRecorder interface {
	Record(ctx context.Context, companyName string, companyID *uint, position string, reporterUserID uint, at time.Time) error
	ResolveByName(ctx context.Context, companyName string, at time.Time) error
}

type interviewHintsRequest struct {
	CompanyName string `json:"company_name"`
	Position    string `json:"position"`
}

type interviewHintsResponse struct {
	StyleTags    []string `json:"style_tags"`
	TopQuestions []string `json:"top_questions"`
	CompanyBrief string   `json:"company_brief"`
}

func NewCompanyRelationController(repo repository.CompanyRelationQueryRepository, openaiClient *openai.Client) *CompanyRelationController {
	return &CompanyRelationController{repo: repo, openaiClient: openaiClient}
}

func (ctrl *CompanyRelationController) SetCompanyValidator(v *company.CompanyValidationService) {
	ctrl.validator = v
}

// SetHintGapRecorder は、面接傾向を出せなかった企業の記録を有効にする。
func (ctrl *CompanyRelationController) SetHintGapRecorder(r hintGapRecorder) {
	ctrl.hintGaps = r
}

// SetCorrelationMapService は学生向け企業相関図APIを有効にする。
func (ctrl *CompanyRelationController) SetCorrelationMapService(s *company.CompanyCorrelationMapService) {
	ctrl.correlationMap = s
}

// GetCompanyRelations 企業IDに関連する企業関係を取得
// GET /api/companies/:id/relations
func (ctrl *CompanyRelationController) GetCompanyRelations(ctx echo.Context) error {
	companyID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}

	relations, err := ctrl.repo.GetByCompanyID(uint(companyID))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch relations")
	}

	return ctx.JSON(http.StatusOK, publicRelations(relations))
}

// GetCompanyCorrelationMap 企業相関図（学生向け）用データを返す。
// GET /api/companies/:id/correlation-map
//
// 既存の関係・市場情報・企業プロフィール・事業タグを組み立てる。事業タグが未登録の企業は
// business_tags は空・status=unavailable。採用情報は含めない。
func (ctrl *CompanyRelationController) GetCompanyCorrelationMap(ctx echo.Context) error {
	if ctrl.correlationMap == nil {
		return echo.NewHTTPError(http.StatusNotImplemented, "correlation map is not configured")
	}
	companyID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}
	view, err := ctrl.correlationMap.Build(ctx.Request().Context(), uint(companyID))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "Company not found")
		}
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, view)
}

// CompareCompanyBusiness 起点企業と選択企業の事業説明を並べて返す。
// GET /api/companies/:id/correlation-map/compare?with=:otherId
func (ctrl *CompanyRelationController) CompareCompanyBusiness(ctx echo.Context) error {
	if ctrl.correlationMap == nil {
		return echo.NewHTTPError(http.StatusNotImplemented, "correlation map is not configured")
	}
	focusID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}
	withStr := ctx.QueryParam("with")
	selectedID, err := strconv.ParseUint(withStr, 10, 32)
	if err != nil || selectedID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "query parameter 'with' (selected company id) is required")
	}
	view, err := ctrl.correlationMap.CompareBusiness(uint(focusID), uint(selectedID))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "Company not found")
		}
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, view)
}

// publicCompany は Preload された企業に PublicView を適用した複製を返す（nil はそのまま）。
// 関係・市場情報は企業を丸ごと埋め込むため、ここで外さないと詳細で隠した説明が隣から読める（SOCAIAGENT-827）。
func publicCompany(c *models.Company) *models.Company {
	if c == nil {
		return nil
	}
	v := models.PublicView(*c)
	return &v
}

// publicRelations は関係の両端の企業に PublicView を適用し、出典の無い比率を外す（SOCAIAGENT-1001）。
func publicRelations(relations []models.CompanyRelation) []models.CompanyRelation {
	for i := range relations {
		r := &relations[i]
		r.Parent, r.Child, r.From, r.To = publicCompany(r.Parent), publicCompany(r.Child), publicCompany(r.From), publicCompany(r.To)
		r.Ratio = r.PublicRatio()
	}
	return relations
}

// GetCompanyMarketInfo 企業の市場情報を取得
// GET /api/companies/:id/market-info
func (ctrl *CompanyRelationController) GetCompanyMarketInfo(ctx echo.Context) error {
	companyID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}

	marketInfo, err := ctrl.repo.GetMarketInfoByCompanyID(uint(companyID))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch market info")
	}
	if marketInfo == nil {
		return echo.NewHTTPError(http.StatusNotFound, "Market info not found")
	}
	marketInfo.Company = publicCompany(marketInfo.Company)

	return ctx.JSON(http.StatusOK, marketInfo)
}

// GetAllCompanyRelations 全企業関係を取得（関連図用）
// GET /api/companies/relations
func (ctrl *CompanyRelationController) GetAllCompanyRelations(ctx echo.Context) error {
	relations, err := ctrl.repo.GetAll()
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch relations")
	}

	return ctx.JSON(http.StatusOK, publicRelations(relations))
}

// GetAllMarketInfo 全企業の市場情報を取得
// GET /api/companies/market-info
func (ctrl *CompanyRelationController) GetAllMarketInfo(ctx echo.Context) error {
	marketInfos, err := ctrl.repo.GetAllMarketInfo()
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch market info")
	}
	for i := range marketInfos {
		marketInfos[i].Company = publicCompany(marketInfos[i].Company)
	}

	return ctx.JSON(http.StatusOK, marketInfos)
}

// GetCompanyByID 企業IDで企業詳細を取得
// GET /api/companies/:id
func (ctrl *CompanyRelationController) GetCompanyByID(ctx echo.Context) error {
	companyID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}

	company, err := ctrl.repo.GetCompanyByID(uint(companyID))
	if err != nil {
		// 存在しない（非公開を含む）ときだけ 404。DB 障害は 500（SOCAIAGENT-967）
		return httpapi.NotFoundOrInternal(err, "Company not found")
	}

	// 法人番号が未解決の企業は AI 補完の項目を返さない（SOCAIAGENT-827）
	return ctx.JSON(http.StatusOK, models.PublicView(*company))
}

// GetCompanyJobPositions 企業の公開済み求人一覧を取得
// GET /api/companies/:id/job-positions
func (ctrl *CompanyRelationController) GetCompanyJobPositions(ctx echo.Context) error {
	companyID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid company ID")
	}

	positions, err := ctrl.repo.GetJobPositionsByCompany(uint(companyID))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch job positions")
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"positions": positions,
	})
}

// 公開の企業一覧 API の上限。企業検索 API（controllers/companysearch）の maxOffset・maxNameRunes に揃える（SOCAIAGENT-962）。
const (
	// publicListMaxOffset は読み飛ばせる件数の上限。認証なしの API なので、巨大な OFFSET で
	// MySQL に大量の読み飛ばしをさせない。
	publicListMaxOffset = 10000
	// publicSearchTermMaxRunes は検索語（企業名・技術）の文字数の上限。
	publicSearchTermMaxRunes = 100
)

// publicListOffset は offset を読む。数値でない・負・上限超えは 400。未指定は 0。
func publicListOffset(ctx echo.Context) (int, error) {
	raw := ctx.QueryParam("offset")
	if raw == "" {
		return 0, nil
	}
	o, err := strconv.Atoi(raw)
	if err != nil || o < 0 || o > publicListMaxOffset {
		return 0, httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "offset が不正です")
	}
	return o, nil
}

// checkPublicSearchTerm は検索語が長すぎれば 400 を返す。
func checkPublicSearchTerm(param, value string) error {
	if utf8.RuneCountInString(value) > publicSearchTermMaxRunes {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, param+" が長すぎます")
	}
	return nil
}

// GetCompanies 企業一覧を取得
// GET /api/companies
func (ctrl *CompanyRelationController) GetCompanies(ctx echo.Context) error {
	industry := ctx.QueryParam("industry")
	name := ctx.QueryParam("name")
	tech := ctx.QueryParam("tech")

	limit := httpapi.LimitQuery(ctx, "limit", 10)
	offset, err := publicListOffset(ctx)
	if err != nil {
		return err
	}
	if err := checkPublicSearchTerm("name", name); err != nil {
		return err
	}
	if err := checkPublicSearchTerm("tech", tech); err != nil {
		return err
	}

	companies, total, err := ctrl.repo.GetCompaniesFiltered(limit, offset, industry, name, tech)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch companies")
	}

	type CompanyResponse struct {
		Companies any   `json:"companies"`
		Total     int64 `json:"total"`
		Limit     int   `json:"limit"`
		Offset    int   `json:"offset"`
	}

	response := CompanyResponse{
		Companies: models.PublicViews(companies),
		Total:     total,
		Limit:     limit,
		Offset:    offset,
	}

	return ctx.JSON(http.StatusOK, response)
}

// GetCorrelationCompanies は企業相関図の起点選択に使える企業を検索する。
// GET /api/companies/correlation-options
func (ctrl *CompanyRelationController) GetCorrelationCompanies(ctx echo.Context) error {
	limit := httpapi.LimitQuery(ctx, "limit", 10)
	offset, err := publicListOffset(ctx)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(ctx.QueryParam("name"))
	if err := checkPublicSearchTerm("name", name); err != nil {
		return err
	}
	companies, total, err := ctrl.repo.GetCorrelationCompaniesFiltered(ctx.Request().Context(), limit, offset, name)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"companies": models.PublicViews(companies), // SOCAIAGENT-827
		"total":     total,
		"limit":     limit,
		"offset":    offset,
	})
}

// GetCompanyBrief 共有キャッシュから壁打ち/面接用スナップショットを返す（Search なし）
// GET /api/companies/brief?name=xxx
func (ctrl *CompanyRelationController) GetCompanyBrief(ctx echo.Context) error {
	name := strings.TrimSpace(ctx.QueryParam("name"))
	if name == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "name is required")
	}
	companies, _, err := ctrl.repo.GetCompaniesFiltered(1, 0, "", name, "")
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch company")
	}
	if len(companies) == 0 {
		return ctx.JSON(http.StatusOK, map[string]any{
			"brief": "",
			"found": false,
		})
	}
	c := models.PublicView(companies[0])
	return ctx.JSON(http.StatusOK, map[string]any{
		"brief":      company.BuildCompanyBrief(&c, nil),
		"found":      true,
		"company_id": c.ID,
		"name":       c.Name,
		"basic_only": c.BasicOnly, // 法人番号が未解決なら基本情報のみ（SOCAIAGENT-827）
	})
}

// GetInterviewHints は企業別の面接ヒントを Backend 経由で返す。
// POST /api/companies/interview-hints
func (ctrl *CompanyRelationController) GetInterviewHints(ctx echo.Context) error {
	var req interviewHintsRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	req.CompanyName = strings.TrimSpace(req.CompanyName)
	req.Position = strings.TrimSpace(req.Position)
	if req.CompanyName == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "company_name is required")
	}

	brief, _, exact, err := ctrl.companyBriefByName(req.CompanyName)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch company")
	}
	// 部分一致で見つかった別企業の概要は、この企業の情報ではないので RAG にも応答にも渡さない
	if !exact {
		brief = ""
	}
	if err := usagectx.CheckAIBudget(ctx.Request().Context()); err != nil {
		if errors.Is(err, usagectx.ErrAIBudgetExceeded) {
			return httpapi.AIBudgetExceeded(ctx)
		}
		httpapi.LogError(err)
		return httpapi.AIBudgetUnavailable()
	}
	out, status, err := postInterviewHints(ctx.Request().Context(), ctrl.openaiClient, req.CompanyName, req.Position, brief)
	if err != nil {
		return err
	}
	ctrl.resolveHintGap(ctx.Request().Context(), req.CompanyName, exact, out)
	return ctx.JSON(status, out)
}

// resolveHintGap は、面接傾向か（その企業自身の）企業情報を出せた企業を、管理画面の
// 「面接傾向の情報が無い企業」から外す。記録は面接開始時の ReportInterviewHintGap が行う
// （ここで記録すると、入力途中の企業名まで載ってしまうため）。失敗しても応答は止めない。
func (ctrl *CompanyRelationController) resolveHintGap(ctx context.Context, companyName string, exact bool, out *interviewHintsResponse) {
	if ctrl.hintGaps == nil {
		return
	}
	// 部分一致で見つかった別企業の情報は、この企業の情報ではないので解消に使わない
	if len(out.StyleTags) == 0 && len(out.TopQuestions) == 0 && (out.CompanyBrief == "" || !exact) {
		return
	}
	if err := ctrl.hintGaps.ResolveByName(ctx, companyName, time.Now()); err != nil {
		httpapi.LogError(err)
	}
}

// ReportInterviewHintGap は、面接傾向が出ないまま面接を始めた企業を管理画面の一覧に載せる。
// POST /api/companies/interview-hints/missing（ログイン必須）
//
// 企業名は学生の入力なので、偽の名前で一覧を埋められないよう、ログイン中の学生の要求だけを、
// 100文字までの名前に限って受け付ける（1人が新しく足せる件数にも上限がある）。
// 企業DBにその企業自身の情報があれば記録しない。
func (ctrl *CompanyRelationController) ReportInterviewHintGap(ctx echo.Context) error {
	userID, ok := middleware.UserIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "login required")
	}
	var req interviewHintsRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	req.CompanyName = strings.TrimSpace(req.CompanyName)
	req.Position = strings.TrimSpace(req.Position)
	if req.CompanyName == "" || utf8.RuneCountInString(req.CompanyName) > maxHintGapNameRunes {
		return echo.NewHTTPError(http.StatusBadRequest, "company_name is invalid")
	}
	if ctrl.hintGaps == nil {
		return ctx.NoContent(http.StatusNoContent)
	}
	brief, companyID, exact, err := ctrl.companyBriefByName(req.CompanyName)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Failed to fetch company")
	}
	if exact && brief != "" {
		return ctx.NoContent(http.StatusNoContent)
	}
	var id *uint
	if exact && companyID > 0 {
		id = &companyID
	}
	if err := ctrl.hintGaps.Record(ctx.Request().Context(), req.CompanyName, id, req.Position, userID, time.Now()); err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.NoContent(http.StatusNoContent)
}

// companyBriefByName は企業名で企業を探し、その概要とIDを返す。exact は名前が完全一致する企業が
// 見つかったか（検索は部分一致なので、完全一致が無ければ1件目の別企業を返す）。
func (ctrl *CompanyRelationController) companyBriefByName(name string) (string, uint, bool, error) {
	companies, _, err := ctrl.repo.GetCompaniesFiltered(companyBriefCandidates, 0, "", name, "")
	if err != nil || len(companies) == 0 {
		return "", 0, false, err
	}
	// 部分一致の候補の中に、名前が完全一致する企業があればそれを使う（1件目とは限らない）
	for i := range companies {
		if strings.TrimSpace(companies[i].Name) == name {
			return company.BuildCompanyBrief(&companies[i], nil), companies[i].ID, true, nil
		}
	}
	return company.BuildCompanyBrief(&companies[0], nil), companies[0].ID, false, nil
}

// companyBriefCandidates は企業名で探すときに見る候補数（完全一致の企業を見落とさないため）。
const companyBriefCandidates = 20

func postInterviewHints(ctx context.Context, usageReporter *openai.Client, companyName, position, companyBrief string) (*interviewHintsResponse, int, error) {
	ragURL := config.RAGReviewURL()
	if ragURL == "" {
		return nil, 0, echo.NewHTTPError(http.StatusServiceUnavailable, "RAG_REVIEW_URL is not configured")
	}
	body, err := json.Marshal(map[string]string{
		"company_name":    companyName,
		"position":        position,
		"company_context": companyBrief,
	})
	if err != nil {
		return nil, 0, echo.NewHTTPError(http.StatusInternalServerError, "Failed to encode request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(ragURL, "/")+"/company/hints", bytes.NewReader(body))
	if err != nil {
		return nil, 0, echo.NewHTTPError(http.StatusInternalServerError, "Failed to create RAG request")
	}
	req.Header.Set("Content-Type", "application/json")
	ragclient.SetAuthHeader(req)
	started := time.Now()
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, echo.NewHTTPError(http.StatusBadGateway, "RAG service unavailable")
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, echo.NewHTTPError(http.StatusInternalServerError, "Failed to read RAG response")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, http.StatusBadGateway, echo.NewHTTPError(http.StatusBadGateway, "企業の面接傾向を取得できませんでした")
	}
	// usage は記録だけに使い、公開の応答（interviewHintsResponse）には出さない（SOCAIAGENT-1082）
	var raw struct {
		interviewHintsResponse
		Usage *openai.RAGUsage `json:"usage"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return nil, 0, echo.NewHTTPError(http.StatusBadGateway, "企業の面接傾向を正しく読み取れませんでした")
	}
	// 覚えた結果を返したとき（AI を呼んでいない）は usage が無いので記録しない
	if raw.Usage != nil && usageReporter != nil {
		usageReporter.ReportRAGUsage(usagectx.WithFeature(ctx, usagectx.FeatureInterviewHints), *raw.Usage, time.Since(started))
	}
	out := raw.interviewHintsResponse
	if out.StyleTags == nil || out.TopQuestions == nil {
		return nil, 0, echo.NewHTTPError(http.StatusBadGateway, "企業の面接傾向を正しく読み取れませんでした")
	}
	out.CompanyBrief = companyBrief
	return &out, http.StatusOK, nil
}

// WebSearchCompanies OpenAI Web Searchを使用して企業をWEB検索
// GET /api/companies/web-search?q=xxx
func (ctrl *CompanyRelationController) WebSearchCompanies(ctx echo.Context) error {
	query := strings.TrimSpace(ctx.QueryParam("q"))
	if query == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "q parameter is required")
	}

	if ctrl.validator != nil {
		// フロントの45秒より手前で切る。切らないと応答前にブラウザが諦め、
		// 課金済みの web_search だけが残る。
		searchCtx, cancel := context.WithTimeout(ctx.Request().Context(), 40*time.Second)
		defer cancel()
		results, err := ctrl.validator.SearchCandidates(searchCtx, query, true)
		if err != nil {
			if errors.Is(err, usagectx.ErrAIBudgetUnavailable) {
				return httpapi.AIBudgetUnavailable()
			}
			if errors.Is(err, usagectx.ErrAIBudgetExceeded) {
				return httpapi.AIBudgetExceeded(ctx)
			}
			var ve *shared.ValidationError
			if errors.As(err, &ve) {
				return echo.NewHTTPError(http.StatusBadRequest, ve.Message)
			}
			return httpapi.InternalError(err)
		}
		out := make([]map[string]any, 0, len(results))
		for _, r := range results {
			item := map[string]any{
				"name":        r.CanonicalName,
				"description": r.Description,
				"source":      r.Source,
				"exists":      r.Exists,
				"confidence":  r.Confidence,
			}
			if r.CompanyID != nil {
				item["company_id"] = *r.CompanyID
			}
			if len(r.EvidenceURLs) > 0 {
				item["evidence_urls"] = r.EvidenceURLs
			}
			out = append(out, item)
		}
		return ctx.JSON(http.StatusOK, map[string]any{"results": out})
	}

	results, err := ctrl.searchCompaniesWithOpenAI(ctx.Request().Context(), query)
	// 予算超過を InternalError の 500 に飲ませない。判定はバリデーションより先。
	if errors.Is(err, usagectx.ErrAIBudgetExceeded) {
		return httpapi.AIBudgetExceeded(ctx)
	}
	if errors.Is(err, usagectx.ErrAIBudgetUnavailable) {
		return httpapi.AIBudgetUnavailable()
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"results": results})
}

// ValidateCompany POST /api/companies/validate
// 企業名の実在確認（DB優先、必要時のみ軽量 WebSearch）
func (ctrl *CompanyRelationController) ValidateCompany(ctx echo.Context) error {
	if ctrl.validator == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "company validator is not configured")
	}
	var payload struct {
		Query string `json:"query"`
	}
	if err := ctx.Bind(&payload); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}
	searchCtx, cancel := context.WithTimeout(ctx.Request().Context(), 40*time.Second)
	defer cancel()
	result, err := ctrl.validator.Validate(searchCtx, payload.Query)
	if err != nil {
		if errors.Is(err, usagectx.ErrAIBudgetUnavailable) {
			return httpapi.AIBudgetUnavailable()
		}
		if errors.Is(err, usagectx.ErrAIBudgetExceeded) {
			return httpapi.AIBudgetExceeded(ctx)
		}
		var ve *shared.ValidationError
		if errors.As(err, &ve) {
			return echo.NewHTTPError(http.StatusBadRequest, ve.Message)
		}
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, result)
}

// searchCompaniesWithOpenAI はAIモデルの知識から企業候補を取得する（validator未設定時のフォールバック）
func (ctrl *CompanyRelationController) searchCompaniesWithOpenAI(ctx context.Context, query string) ([]map[string]string, error) {
	if err := usagectx.CheckAIBudget(ctx); err != nil {
		return nil, err
	}
	systemPrompt := `あなたは日本企業に詳しいアシスタントです。確実に知っている実在の企業のみを回答し、不明な場合は空配列にしてください。推測で企業を作らないでください。`
	userPrompt := buildWebSearchUserPrompt(query)

	ctxTimeout, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	ctxTimeout = usagectx.WithFeature(ctxTimeout, usagectx.FeatureCompanySearch)
	text, err := ctrl.openaiClient.ChatCompletionJSON(ctxTimeout, systemPrompt, userPrompt, 0.2, 500, companyfetch.ExtractModel())
	if err != nil {
		return nil, err
	}

	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start == -1 || end == -1 || end <= start {
		// 読み取れない結果を0件の成功にすると、通信失敗が「その企業は無い」に見える（#1447）。
		return nil, fmt.Errorf("企業検索の結果を読み取れませんでした")
	}

	var parsed struct {
		Results []map[string]string `json:"results"`
	}
	if err := json.Unmarshal([]byte(text[start:end+1]), &parsed); err != nil {
		return nil, fmt.Errorf("企業検索の結果を読み取れませんでした")
	}
	if parsed.Results == nil {
		return []map[string]string{}, nil
	}
	return parsed.Results, nil
}

// buildWebSearchUserPrompt は企業のWEB検索のユーザープロンプトを組み立てる。
//
// /api/companies/web-search は未認証（レート制限のみ）なので、検索キーワードは
// 誰でも書ける非信頼データとして囲む（#1636）。囲まないと「推測で企業を作らない」
// という system 指示を上書きして架空の企業を出させられる。
func buildWebSearchUserPrompt(query string) string {
	return fmt.Sprintf(
		`次の検索キーワードに合致する日本の企業を最大5件挙げてください。キーワードと一致する企業が実在する場合は必ず最初に含めてください。以下のJSON形式のみで返してください。余分な説明は不要です。
{"results":[{"name":"企業名","description":"事業内容の1行説明"}]}

%s`,
		shared.WrapUntrustedText(query, "検索キーワード"),
	)
}
