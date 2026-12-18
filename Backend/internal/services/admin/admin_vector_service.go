package admin

import (
	"Backend/internal/config"
	"Backend/internal/openai"
	"Backend/internal/usagectx"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"Backend/internal/ragclient"
)

// AdminVectorService は RAG ベクトルDB管理 API へのアクセスを担う。
type AdminVectorService struct {
	ragBaseURL   string
	httpClient   *http.Client
	usage        ragUsageReporter
	researchRepo interface {
		ResetIndexed(ctx context.Context) (int64, error)
	}
}

// ErrCompanyResearchReindexQueue indicates that Chroma was cleared but MySQL
// could not be queued for rebuilding. The admin must retry after DB recovery.
var ErrCompanyResearchReindexQueue = errors.New("company research reindex queue failed after RAG reset")

// ErrCompanyResearchResetUnknown は RAG へのリセット要求の結果が分からない（送信後のタイムアウト・切断など）ことを表す。
// 削除済みの可能性がある。RAG 側のリセットは削除済みでも成功するので、同じ API の再実行で回復する。
var ErrCompanyResearchResetUnknown = errors.New("company research RAG reset result unknown")

// SetCompanyResearchRepository は再ベクトル化対象を戻すリポジトリを設定する。
func (s *AdminVectorService) SetCompanyResearchRepository(repo interface {
	ResetIndexed(ctx context.Context) (int64, error)
}) {
	s.researchRepo = repo
}

// ragUsageReporter は openai.Client が満たす。
type ragUsageReporter interface {
	ReportRAGUsage(ctx context.Context, usage openai.RAGUsage, latency time.Duration)
}

// SetUsageReporter は再埋め込みの使用量の記録先を設定する（SOCAIAGENT-555）。
func (s *AdminVectorService) SetUsageReporter(r ragUsageReporter) { s.usage = r }

func NewAdminVectorService() *AdminVectorService {
	base := config.RAGReviewURL()
	return &AdminVectorService{
		ragBaseURL: strings.TrimRight(base, "/"),
		httpClient: &http.Client{Timeout: 120 * time.Second},
	}
}

func (s *AdminVectorService) Configured() bool {
	return s.ragBaseURL != ""
}

type AdminVectorProxyResult struct {
	StatusCode int
	Payload    any
}

func (s *AdminVectorService) Status(ctx context.Context, company string) (*AdminVectorProxyResult, error) {
	endpoint := s.ragBaseURL + "/vector/status"
	if company = strings.TrimSpace(company); company != "" {
		endpoint += "?company=" + url.QueryEscape(company)
	}
	return s.proxyJSON(ctx, http.MethodGet, endpoint, nil)
}

func (s *AdminVectorService) Reembed(ctx context.Context, body []byte) (*AdminVectorProxyResult, error) {
	started := time.Now()
	res, err := s.proxyJSON(ctx, http.MethodPost, s.ragBaseURL+"/vector/reembed", body)
	if err != nil {
		return nil, err
	}
	s.consumeUsage(ctx, res, time.Since(started))
	return res, nil
}

// consumeUsage は再埋め込みの応答の usage（取り直しの Web Search・要約。SOCAIAGENT-555）を api_call_logs へ記録し、
// 管理画面へ返す本文からは取り除く。読めない usage は記録だけ諦める（応答は壊さない）。
func (s *AdminVectorService) consumeUsage(ctx context.Context, res *AdminVectorProxyResult, latency time.Duration) {
	payload, ok := res.Payload.(map[string]any)
	if !ok {
		return
	}
	raw, ok := payload["usage"]
	if !ok {
		return
	}
	delete(payload, "usage")
	if s.usage == nil || raw == nil {
		return
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return
	}
	var usage openai.RAGUsage
	if err := json.Unmarshal(b, &usage); err != nil {
		return
	}
	// 管理画面からの取り直しの機能名で記録する（実行主体は管理者のリクエストの context から取る）。
	// 企業 Search の月次予算の判定を通らない操作なので、予算で数える企業検索（company_search）とは分ける（SOCAIAGENT-992）。
	s.usage.ReportRAGUsage(usagectx.WithFeature(ctx, usagectx.FeatureCompanyVectorReembed), usage, latency)
}

// QueueCompanyResearchReindex は保存本文を次回の企業研究インデックスジョブで再処理する。
func (s *AdminVectorService) QueueCompanyResearchReindex(ctx context.Context) (*AdminVectorProxyResult, error) {
	if !s.Configured() {
		return nil, fmt.Errorf("RAG is not configured")
	}
	if s.researchRepo == nil {
		return nil, fmt.Errorf("company research repository is not configured")
	}
	reset, err := s.proxyJSON(ctx, http.MethodPost, s.ragBaseURL+"/company-research/reset", nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCompanyResearchResetUnknown, err)
	}
	if reset.StatusCode < http.StatusOK || reset.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("RAG company research reset returned status %d", reset.StatusCode)
	}
	count, err := s.researchRepo.ResetIndexed(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCompanyResearchReindexQueue, err)
	}
	return &AdminVectorProxyResult{StatusCode: http.StatusAccepted, Payload: map[string]any{
		"queued_documents": count,
		"message":          "保存済み本文を次回の企業研究インデックスジョブで再ベクトル化します",
	}}, nil
}

func (s *AdminVectorService) proxyJSON(ctx context.Context, method, endpoint string, body []byte) (*AdminVectorProxyResult, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	ragclient.SetAuthHeader(req)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("RAG request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read RAG response: %w", err)
	}

	var payload any
	if len(respBody) > 0 {
		if err := json.Unmarshal(respBody, &payload); err != nil {
			payload = map[string]any{"raw": string(respBody)}
		}
	} else {
		payload = map[string]any{}
	}
	return &AdminVectorProxyResult{StatusCode: resp.StatusCode, Payload: payload}, nil
}
