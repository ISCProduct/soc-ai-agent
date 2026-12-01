package openai

import (
	"context"
	"errors"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// Embedding の期限と再試行（SOCAIAGENT-656）。上限の考え方はチャットの経路（chatCompletionCallTimeout・
// chatCompletionAttemptCap）と同じで、埋め込みは応答が短いので1回あたりを短くする。テストで短縮できるよう変数にしている。
var (
	embeddingCallTimeout = 60 * time.Second
	embeddingAttemptCap  = 20 * time.Second
	embeddingMaxAttempts = 3
)

func (cli *Client) Embedding(ctx context.Context, input string, modelOverride ...string) ([]float32, error) {
	if err := cli.ensureEmbedding(); err != nil {
		return nil, err
	}
	input, err := guardInput(ctx, input)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input) == "" {
		return nil, errors.New("embedding input is empty")
	}

	// 埋め込みモデルは AI_EMBEDDING_MODEL / OPENAI_EMBEDDING_MODEL の解決結果を使う(#1293)
	model := cli.EmbeddingModel
	if len(modelOverride) > 0 && strings.TrimSpace(modelOverride[0]) != "" {
		model = modelOverride[0]
	}
	if strings.TrimSpace(model) == "" {
		model = "text-embedding-3-small"
	}

	// 呼び出し全体と1回ごとに期限を付ける（SOCAIAGENT-656）。SDK の http.Client には期限が無いので、
	// 付けないと応答しない相手に対して接続と goroutine が残り続ける。
	callCtx, cancelCall := context.WithTimeout(ctx, embeddingCallTimeout)
	defer cancelCall()
	start := time.Now()
	var lastErr error
	for attempt := 1; attempt <= embeddingMaxAttempts; attempt++ {
		attemptTimeout, err := callAttemptTimeout(callCtx, embeddingAttemptCap)
		if err != nil {
			return nil, wrapCallTimeout(err)
		}
		ctxReq, cancel := context.WithTimeout(withFallbackFlag(callCtx), attemptTimeout)
		resp, err := cli.embedC.CreateEmbeddings(ctxReq, openai.EmbeddingRequest{
			Model: openai.EmbeddingModel(model),
			Input: []string{input},
		})
		cancel()
		if err == nil {
			// 結果が空でも課金されたトークンは記録する（SOCAIAGENT-655）。記録してから空を判定する
			if resp.Usage.PromptTokens > 0 {
				cli.reportUsage(ctxReq, usageReport{
					provider:     cli.embeddingProvider,
					model:        model,
					promptTokens: resp.Usage.PromptTokens,
					latency:      time.Since(start),
				})
			}
			if len(resp.Data) == 0 {
				return nil, errors.New("empty embedding response")
			}
			return resp.Data[0].Embedding, nil
		}
		lastErr = err
		if err := callCtx.Err(); err != nil {
			return nil, wrapCallTimeout(err)
		}
		// 再試行の判定はチャットの経路と同じ（SOCAIAGENT-655）。429 以外の 4xx は送り直しても直らない
		if isNonRetryableAPIErr(lastErr) || attempt == embeddingMaxAttempts {
			break
		}
		select {
		case <-callCtx.Done():
			return nil, wrapCallTimeout(callCtx.Err())
		case <-time.After(chatCompletionBackoff(attempt)):
		}
	}
	return nil, wrapCallTimeout(lastErr)
}
