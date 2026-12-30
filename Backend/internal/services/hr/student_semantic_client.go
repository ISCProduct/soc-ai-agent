package hr

import (
	"Backend/internal/config"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Backend/internal/openai"
	"Backend/internal/ragclient"
	"Backend/internal/usagectx"
)

// ErrSemanticSearchUnavailable はRAGサービス未設定・不通のとき（503で返す）。
var ErrSemanticSearchUnavailable = errors.New("semantic search unavailable")

const semanticSearchTimeout = 20 * time.Second

type semanticQueryRequest struct {
	Query string `json:"query"`
	TopK  int    `json:"top_k"`
}

type semanticQueryHit struct {
	UserID uint    `json:"user_id"`
	Score  float64 `json:"score"`
}

type semanticQueryResponse struct {
	Hits  []semanticQueryHit `json:"hits"`
	Usage *openai.RAGUsage   `json:"usage"`
}

// semanticIndexResponse は登録の応答のうち、使用量だけを読む（SOCAIAGENT-1082）。
type semanticIndexResponse struct {
	Usage *openai.RAGUsage `json:"usage"`
}

type semanticIndexRequest struct {
	UserID uint   `json:"user_id"`
	Text   string `json:"text"`
}

// StudentSemanticClient は RAG の学生プロフィール検索エンドポイントを呼ぶ（#1094）。
type StudentSemanticClient struct {
	client *http.Client
	// usage は RAG が返した埋め込みの使用量を記録する先（SOCAIAGENT-1082）。nil なら記録しない
	usage *openai.Client
}

func NewStudentSemanticClient() *StudentSemanticClient {
	return &StudentSemanticClient{client: &http.Client{Timeout: semanticSearchTimeout}}
}

// SetUsageReporter は RAG の使用量の記録先を設定する（SOCAIAGENT-1082）。
func (c *StudentSemanticClient) SetUsageReporter(cli *openai.Client) {
	c.usage = cli
}

// reportUsage は RAG が返した使用量を機能名付きで記録する。古い RAG は usage を返さないので記録しない。
func (c *StudentSemanticClient) reportUsage(ctx context.Context, feature string, u *openai.RAGUsage, started time.Time) {
	if c.usage == nil || u == nil {
		return
	}
	c.usage.ReportRAGUsage(usagectx.WithFeature(ctx, feature), *u, time.Since(started))
}

func ragBaseURL() string {
	return strings.TrimRight(config.RAGReviewURL(), "/")
}

func (c *StudentSemanticClient) do(ctx context.Context, method, path string, payload any, out any) error {
	base := ragBaseURL()
	if base == "" {
		return ErrSemanticSearchUnavailable
	}
	var body *bytes.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	ragclient.SetAuthHeader(req)

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSemanticSearchUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: status %d", ErrSemanticSearchUnavailable, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Query は自然文クエリに意味的に近い学生IDを関連度順で返す。
func (c *StudentSemanticClient) Query(ctx context.Context, query string, topK int) ([]uint, error) {
	var res semanticQueryResponse
	started := time.Now()
	if err := c.do(ctx, http.MethodPost, "/student-search/query",
		semanticQueryRequest{Query: query, TopK: topK}, &res); err != nil {
		return nil, err
	}
	c.reportUsage(ctx, usagectx.FeatureStudentSearch, res.Usage, started)
	ids := make([]uint, 0, len(res.Hits))
	for _, h := range res.Hits {
		if h.UserID > 0 {
			ids = append(ids, h.UserID)
		}
	}
	return ids, nil
}

// Index は学生プロフィールをベクトル化して登録・更新する。
func (c *StudentSemanticClient) Index(ctx context.Context, userID uint, text string) error {
	var res semanticIndexResponse
	started := time.Now()
	if err := c.do(ctx, http.MethodPost, "/student-search/index",
		semanticIndexRequest{UserID: userID, Text: text}, &res); err != nil {
		return err
	}
	c.reportUsage(ctx, usagectx.FeatureStudentIndex, res.Usage, started)
	return nil
}

// Delete は学生のベクトルを削除する（公開同意の撤回・退会時）。
func (c *StudentSemanticClient) Delete(ctx context.Context, userID uint) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/student-search/%d", userID), nil, nil)
}
