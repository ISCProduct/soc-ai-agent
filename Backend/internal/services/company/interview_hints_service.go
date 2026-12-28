package company

import (
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/ragclient"
	"Backend/internal/usagectx"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// 面接ヒントの RAG 失敗。Controller が従来と同じステータスと文言へ対応する。
var (
	ErrHintsRAGNotConfigured = errors.New("RAG_REVIEW_URL is not configured")
	ErrHintsRAGUnavailable   = errors.New("RAG service unavailable")
	ErrHintsRAGBadResponse   = errors.New("企業の面接傾向を取得できませんでした")
	ErrHintsRAGInvalidBody   = errors.New("企業の面接傾向を正しく読み取れませんでした")
	ErrHintsRAGEncode        = errors.New("Failed to encode request")
	ErrHintsRAGRequest       = errors.New("Failed to create RAG request")
	ErrHintsRAGRead          = errors.New("Failed to read RAG response")
)

const companyBriefCandidates = 20

// InterviewHints は面接ヒント API の公開応答と同じ形。usage は含めない。
type InterviewHints struct {
	StyleTags    []string `json:"style_tags"`
	TopQuestions []string `json:"top_questions"`
	CompanyBrief string   `json:"company_brief"`
}

// companyNameLookup は企業名検索に必要な参照だけを受け取る。
type companyNameLookup interface {
	GetCompaniesFiltered(limit, offset int, industry, name, tech string) ([]models.Company, int64, error)
}

// InterviewHintsService は企業概要の解決と RAG の面接ヒント取得を担う。
type InterviewHintsService struct {
	repo  companyNameLookup
	usage *openai.Client
}

func NewInterviewHintsService(repo companyNameLookup, usage *openai.Client) *InterviewHintsService {
	return &InterviewHintsService{repo: repo, usage: usage}
}

// BriefByName は企業名で最大20件探し、完全一致があればその概要を返す。
// exact が false のときは部分一致の1件目を返す（呼び出し側が RAG へ渡さない判断に使う）。
func (s *InterviewHintsService) BriefByName(name string) (string, uint, bool, error) {
	companies, _, err := s.repo.GetCompaniesFiltered(companyBriefCandidates, 0, "", name, "")
	if err != nil || len(companies) == 0 {
		return "", 0, false, err
	}
	for i := range companies {
		if strings.TrimSpace(companies[i].Name) == name {
			return BuildCompanyBrief(&companies[i], nil), companies[i].ID, true, nil
		}
	}
	return BuildCompanyBrief(&companies[0], nil), companies[0].ID, false, nil
}

// FirstCompany は /brief と同じく、名前検索の先頭1件を返す。
func (s *InterviewHintsService) FirstCompany(name string) (models.Company, bool, error) {
	companies, _, err := s.repo.GetCompaniesFiltered(1, 0, "", name, "")
	if err != nil || len(companies) == 0 {
		return models.Company{}, false, err
	}
	return companies[0], true, nil
}

// FetchHints は RAG の /company/hints を呼び、応答を検証して返す。
func (s *InterviewHintsService) FetchHints(ctx context.Context, companyName, position, companyBrief string) (*InterviewHints, error) {
	ragURL := config.RAGReviewURL()
	if ragURL == "" {
		return nil, ErrHintsRAGNotConfigured
	}
	body, err := json.Marshal(map[string]string{
		"company_name":    companyName,
		"position":        position,
		"company_context": companyBrief,
	})
	if err != nil {
		return nil, ErrHintsRAGEncode
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(ragURL, "/")+"/company/hints", bytes.NewReader(body))
	if err != nil {
		return nil, ErrHintsRAGRequest
	}
	req.Header.Set("Content-Type", "application/json")
	ragclient.SetAuthHeader(req)
	started := time.Now()
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, ErrHintsRAGUnavailable
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, ErrHintsRAGRead
	}
	if resp.StatusCode != http.StatusOK {
		return nil, ErrHintsRAGBadResponse
	}
	var raw struct {
		InterviewHints
		Usage *openai.RAGUsage `json:"usage"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return nil, ErrHintsRAGInvalidBody
	}
	if raw.Usage != nil && s.usage != nil {
		s.usage.ReportRAGUsage(usagectx.WithFeature(ctx, usagectx.FeatureInterviewHints), *raw.Usage, time.Since(started))
	}
	out := raw.InterviewHints
	if out.StyleTags == nil || out.TopQuestions == nil {
		return nil, ErrHintsRAGInvalidBody
	}
	out.CompanyBrief = companyBrief
	return &out, nil
}
