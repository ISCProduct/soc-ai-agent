package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/getsentry/sentry-go"
)

// truncationFlagKey は「出力が max_output_tokens で切れたか」を呼び出し側へ
// 伝えるためのコンテキストキー（#1529）。doResponses が書き、呼び出し側が読む。
//
// 戻り値で返さないのは、Responses API の呼び出しが
// doResponses → callResponsesAPI → …WithTempFallback → 各公開メソッド と4段あり、
// 全段の戻り値を増やすと12箇所の呼び出し元を巻き込むため。
// フォールバック判定（withFallbackFlag）と同じ形に揃えている。
type truncationFlagKey struct{}

// WithTruncationFlag は上限到達フラグをコンテキストに載せる。
//
// 切れた出力を「壊れていない出力」として扱いたくない呼び出し側だけが載せる。
// 載せない呼び出し側の挙動は変わらない（従来どおり途中までの本文を受け取る）。
//
// フラグが表すのは「最後の応答が切れていたか」である。公開メソッドは
// 空応答・上限エラーのときに条件を変えて呼び直すので、立ったままにすると
// 「1回目が上限に当たり、出力枠を倍にした2回目が成功した」場合に
// 正常な応答を切れた扱いにしてしまう。
//
// したがって1つのフラグ付きコンテキストは1回の論理呼び出しで使い切ること。
// 並行する複数の呼び出しで共有すると「最後の応答」がどれか決まらない。
func WithTruncationFlag(ctx context.Context) context.Context {
	return context.WithValue(ctx, truncationFlagKey{}, &atomic.Bool{})
}

// OutputTruncated は WithTruncationFlag を通したコンテキストで、
// 最後の応答が max_output_tokens により途中で切れたかを返す。
func OutputTruncated(ctx context.Context) bool {
	flag, ok := ctx.Value(truncationFlagKey{}).(*atomic.Bool)
	return ok && flag.Load()
}

// setOutputTruncated は今回の応答が上限到達だったかをコンテキストへ記録する。
func setOutputTruncated(ctx context.Context, truncated bool) {
	if flag, ok := ctx.Value(truncationFlagKey{}).(*atomic.Bool); ok {
		flag.Store(truncated)
	}
}

// truncationReasonMaxTokens は Responses API が返す上限到達の理由。
const truncationReasonMaxTokens = "max_output_tokens"

// errEmptyResponse は Responses API が本文を返さなかったことを表す（呼び出し側は形式や上限を変えて再試行する）。
var errEmptyResponse = errors.New("empty response from responses api")

// errMaxOutputTokens は応答が max_output_tokens で途中で切れたことを表す。
var errMaxOutputTokens = errors.New(truncationReasonMaxTokens)

// Responses API の text.format.type に入れる値。
//
// textFormatNone は text を送らない（Chat Completions の response_format 未指定に相当）。
// textFormatJSON は JSON mode。指定すると本文が素の JSON になり、コードフェンスや
// 前置きが付かなくなる（#1583）。Chat Completions の
// response_format={"type":"json_object"} と同じ強制で、プロンプト側に "JSON" の語が
// 必要な点も同じ。
const (
	textFormatNone = ""
	textFormatText = "text"
	textFormatJSON = "json_object"
)

type responsesRequest struct {
	Model           string           `json:"model"`
	Input           any              `json:"input"`
	MaxOutputTokens int              `json:"max_output_tokens,omitempty"`
	Temperature     *float32         `json:"temperature,omitempty"`
	Text            any              `json:"text,omitempty"`
	Stream          bool             `json:"stream,omitempty"`
	Reasoning       any              `json:"reasoning,omitempty"`
	Tools           []map[string]any `json:"tools,omitempty"`
	ToolChoice      any              `json:"tool_choice,omitempty"`
}

// countWebSearchTools はリクエストに含まれる web_search ツールの数を返す。
//
// web_search は検索結果の固定トークンに加えて1コール単位のツール料が課金される。
// モデル名からは判別できない（同じ gpt-4o-mini でも通常のチャットと混ざる）ため、
// リクエスト内容から数える。
func countWebSearchTools(tools []map[string]any) int {
	n := 0
	for _, t := range tools {
		if v, ok := t["type"].(string); ok && strings.HasPrefix(v, "web_search") {
			n++
		}
	}
	return n
}

func (cli *Client) callResponsesAPI(ctx context.Context, input any, model string, temperature *float32, maxOutputTokens int, textFormat string) (string, error) {
	payload := responsesRequest{
		Model:           model,
		Input:           input,
		MaxOutputTokens: maxOutputTokens,
		Temperature:     temperature,
	}
	// reasoning.effort は o1/o3 系の推論モデルのみサポート。
	// gpt-4o-mini 等の標準モデルで送ると unsupported_parameter エラーになる。
	if isReasoningModel(model) {
		payload.Reasoning = map[string]string{"effort": "low"}
	}
	if textFormat != textFormatNone {
		payload.Text = map[string]any{
			"format": map[string]string{
				"type": textFormat,
			},
		}
	}
	return cli.doResponses(ctx, payload)
}

// ResponsesAPIError は Responses API が 2xx 以外を返したときのエラー。
// ステータスコードを保持することで、本文が空でもエラー内容が判別でき、
// 429 / 5xx の再試行判定（isRetryableAPIErr）も機能する。
type ResponsesAPIError struct {
	StatusCode int
	Body       string
}

func (e *ResponsesAPIError) Error() string {
	body := strings.TrimSpace(e.Body)
	if body == "" {
		return fmt.Sprintf("responses API がステータス %d を返しました（本文なし）", e.StatusCode)
	}
	return fmt.Sprintf("responses API がステータス %d を返しました: %s", e.StatusCode, body)
}

// Retryable は 429 / 5xx を再試行可能とみなす。
func (e *ResponsesAPIError) Retryable() bool {
	return e.StatusCode == http.StatusTooManyRequests || e.StatusCode >= 500
}

// Responses API のレスポンスのうち、読む部分。
type responsesContent struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Refusal string `json:"refusal"`
}
type responsesOutput struct {
	Content []responsesContent `json:"content"`
}
type promptTokensDetails struct {
	CachedTokens int `json:"cached_tokens,omitempty"`
}
type responsesUsage struct {
	InputTokens         int                  `json:"input_tokens"`
	OutputTokens        int                  `json:"output_tokens"`
	PromptTokensDetails *promptTokensDetails `json:"prompt_tokens_details,omitempty"`
}
type responsesResponse struct {
	Output            []responsesOutput `json:"output"`
	OutputText        string            `json:"output_text"`
	Usage             responsesUsage    `json:"usage"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
}
type responsesErrorWrapper struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// doResponses は Responses API を1回呼び、本文のテキストを返す。
func (cli *Client) doResponses(ctx context.Context, payload responsesRequest) (string, error) {
	ctx = withFallbackFlag(ctx)
	// ensureText と二重管理にすると local プロバイダで Responses 系が全滅するため、
	// ここも同じガードに寄せる（#1293 レビュー指摘）
	if err := cli.ensureText(); err != nil {
		return "", err
	}

	respBody, start, err := cli.postResponses(ctx, payload)
	if err != nil {
		return "", err
	}

	var parsed responsesResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	// 上限到達は本文が途中まで返っていても起きる。本文の取り出しより
	// 先に記録しないと、切れた本文が正常な応答として呼び出し側へ渡る（#1529）。
	// 切れていなければ下げる（出力枠を増やした再試行が成功した場合に効く）。
	setOutputTruncated(ctx, parsed.IncompleteDetails.Reason == truncationReasonMaxTokens)
	cli.recordResponsesUsage(ctx, payload, parsed.Usage, time.Since(start))
	return extractResponsesText(parsed, respBody)
}

// postResponses はリクエストを送り、2xx の本文を返す。2xx 以外は *ResponsesAPIError。
// 戻り値の時刻は送信の直前で、使用量の latency の起点になる。
func (cli *Client) postResponses(ctx context.Context, payload responsesRequest) ([]byte, time.Time, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, time.Time{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cli.BaseURL()+"/responses", bytes.NewReader(body))
	if err != nil {
		return nil, time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cli.textKey)
	req.Header.Set("Content-Type", "application/json")

	client := cli.httpClientFor("text", 120*time.Second)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, start, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, start, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, start, &ResponsesAPIError{StatusCode: resp.StatusCode, Body: string(respBody)}
	}
	return respBody, start, nil
}

// recordResponsesUsage はトークン使用量を費用計測へ送り、プロンプトキャッシュの利用をログに出す。
func (cli *Client) recordResponsesUsage(ctx context.Context, payload responsesRequest, usage responsesUsage, latency time.Duration) {
	if usage.InputTokens <= 0 && usage.OutputTokens <= 0 {
		return
	}
	cli.reportUsage(ctx, usageReport{
		provider:         cli.textProvider,
		model:            payload.Model,
		promptTokens:     usage.InputTokens,
		completionTokens: usage.OutputTokens,
		latency:          latency,
		cacheHit:         usage.PromptTokensDetails != nil && usage.PromptTokensDetails.CachedTokens > 0,
		webSearchCalls:   countWebSearchTools(payload.Tools),
	})
	if usage.PromptTokensDetails == nil {
		return
	}
	cached := usage.PromptTokensDetails.CachedTokens
	var hit float64
	if usage.InputTokens > 0 {
		hit = float64(cached) / float64(usage.InputTokens)
	}
	// 日本語プレーンテキストログ: 見込まれる改善率、キャッシュ利用、ヒット率
	if cached > 0 && usage.InputTokens > 0 {
		log.Printf("[openai] model=%s OpenAIプロンプトキャッシュ: 見込まれる改善率=%.2f%% キャッシュ利用=%d/%d ヒット率=%.2f", payload.Model, hit*100, cached, usage.InputTokens, hit)
	} else {
		log.Printf("[openai] model=%s OpenAIプロンプトキャッシュ: 見込まれる改善率=0.00%% キャッシュ利用=%d/%d ヒット率=0.00", payload.Model, cached, usage.InputTokens)
	}
	// JSON structured log for machines
	if jl, err := json.Marshal(map[string]any{
		"event":          "openai_prompt_cache",
		"model":          payload.Model,
		"cached_tokens":  cached,
		"input_tokens":   usage.InputTokens,
		"cache_hit_rate": hit,
	}); err == nil {
		log.Println(string(jl))
	}
}

// extractResponsesText はレスポンスから本文のテキストを取り出す。
// output_text → error.message → output[].content[] の順に見て、
// 拒否(refusal)や空応答はエラーにする。
func extractResponsesText(parsed responsesResponse, respBody []byte) (string, error) {
	if strings.TrimSpace(parsed.OutputText) != "" {
		return strings.TrimSpace(parsed.OutputText), nil
	}
	var parsedErr responsesErrorWrapper
	if err := json.Unmarshal(respBody, &parsedErr); err == nil {
		if strings.TrimSpace(parsedErr.Error.Message) != "" {
			return "", errors.New(parsedErr.Error.Message)
		}
	}

	var parts []string
	for _, out := range parsed.Output {
		for _, c := range out.Content {
			if strings.TrimSpace(c.Text) != "" {
				parts = append(parts, strings.TrimSpace(c.Text))
				continue
			}
			if strings.TrimSpace(c.Refusal) != "" {
				return "", errors.New(strings.TrimSpace(c.Refusal))
			}
		}
	}
	if len(parts) == 0 {
		if strings.TrimSpace(parsed.IncompleteDetails.Reason) != "" {
			if parsed.IncompleteDetails.Reason == truncationReasonMaxTokens {
				return "", fmt.Errorf("%w: %w", errEmptyResponse, errMaxOutputTokens)
			}
			return "", fmt.Errorf("%w: %s", errEmptyResponse, parsed.IncompleteDetails.Reason)
		}
		snippet := strings.TrimSpace(string(respBody))
		if len(snippet) > 1000 {
			snippet = snippet[:1000]
		}
		return "", fmt.Errorf("%w: %s", errEmptyResponse, snippet)
	}
	return strings.Join(parts, "\n"), nil
}

// isReasoningModel は o1/o3 系の推論モデルかどうかを判定します。
// reasoning.effort パラメータはこれらのモデルのみサポートされています。
func isReasoningModel(model string) bool {
	lower := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(lower, "o1") || strings.HasPrefix(lower, "o3") || strings.HasPrefix(lower, "o-")
}

func isUnsupportedTemperatureErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Unsupported parameter") && strings.Contains(msg, "temperature")
}

func isUnsupportedResponseFormatErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "response_format") && strings.Contains(msg, "Unsupported")
}

func isBetaLimitationsErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "beta-limitations") && strings.Contains(msg, "temperature")
}

func isModelNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "model") && (strings.Contains(msg, "not found") || strings.Contains(msg, "does not exist") || strings.Contains(msg, "unsupported"))
}

// isMaxOutputTokensErr は出力上限に当たったエラーかを返す。
// 番兵で包んだもののほか、API のエラー本文・空応答の本文に max_output_tokens が出る場合も従来どおり上限到達とみなす。
// 外部の本文を文字列で見るのはこの関数の中だけにする。
func isMaxOutputTokensErr(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, errMaxOutputTokens) || strings.Contains(err.Error(), truncationReasonMaxTokens)
}

func (cli *Client) callResponsesAPIWithTempFallback(ctx context.Context, input any, model string, temperature *float32, maxOutputTokens int, textFormat string) (string, error) {
	content, err := cli.callResponsesAPI(ctx, input, model, temperature, maxOutputTokens, textFormat)
	if err != nil && isUnsupportedTemperatureErr(err) {
		return cli.callResponsesAPI(ctx, input, model, nil, maxOutputTokens, textFormat)
	}
	return content, err
}

func (cli *Client) Responses(ctx context.Context, input string, modelOverride ...string) (string, error) {
	if err := cli.ensureText(); err != nil {
		return "", err
	}
	input, err := guardInput(ctx, input)
	if err != nil {
		return "", err
	}

	model := cli.DefaultModel
	if len(modelOverride) > 0 && modelOverride[0] != "" {
		model = modelOverride[0]
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}

	callCtx, cancelCall := context.WithTimeout(ctx, responsesCallTimeout)
	defer cancelCall()

	var lastErr error
	// attempts を 5 回に増やし、各リクエストにタイムアウトを設定
	const maxAttempts = 5
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		attemptTimeout, err := callAttemptTimeout(callCtx, responsesAttemptCap)
		if err != nil {
			return "", wrapCallTimeout(err)
		}
		ctxReq, cancel := context.WithTimeout(callCtx, attemptTimeout)
		messageInput := []map[string]any{
			{
				"role": "user",
				"content": []map[string]string{
					{
						"type": "input_text",
						"text": input,
					},
				},
			},
		}
		content, err := cli.callResponsesAPI(ctxReq, messageInput, model, nil, 600, textFormatText)
		if errors.Is(err, errEmptyResponse) {
			// キャッシュ活用のため、system/user を分離したまま再試行する（combinedPrompt を作らない）
			content, err = cli.callResponsesAPI(ctxReq, messageInput, model, nil, 600, textFormatNone)
		}
		if errors.Is(err, errEmptyResponse) {
			// それでも空応答なら maxOutputTokens を増やして再試行（system/user を分離したまま）
			content, err = cli.callResponsesAPI(ctxReq, messageInput, model, nil, 1200, textFormatNone)
		}
		if isMaxOutputTokensErr(err) {
			content, err = cli.callResponsesAPI(ctxReq, messageInput, model, nil, 1200, textFormatText)
		}
		cancel()

		if err == nil && strings.TrimSpace(content) != "" {
			return strings.TrimSpace(content), nil
		}
		if err == nil {
			lastErr = errors.New("empty response from model")
			println("OpenAI API empty content (attempt", attempt, ")")
		} else {
			lastErr = err
			println("OpenAI API error (attempt", attempt, "):", err.Error())
		}

		if stop := waitBeforeRetry(callCtx, lastErr, attempt, maxAttempts); stop {
			if callCtx.Err() != nil {
				return "", wrapCallTimeout(callCtx.Err())
			}
			return "", lastErr
		}
	}

	if lastErr == nil {
		lastErr = errors.New("no response from model")
	}
	return "", lastErr
}
func (cli *Client) ResponsesWithTemperature(ctx context.Context, systemPrompt, userPrompt string, temperature float32, modelOverride ...string) (string, error) {
	if err := cli.ensureText(); err != nil {
		return "", err
	}
	userPrompt, err := guardInput(ctx, userPrompt)
	if err != nil {
		return "", err
	}

	model := cli.DefaultModel
	if len(modelOverride) > 0 && modelOverride[0] != "" {
		model = modelOverride[0]
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}

	callCtx, cancelCall := context.WithTimeout(ctx, responsesCallTimeout)
	defer cancelCall()

	var lastErr error
	const maxAttempts = 5
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		attemptTimeout, err := callAttemptTimeout(callCtx, responsesAttemptCap)
		if err != nil {
			return "", wrapCallTimeout(err)
		}
		ctxReq, cancel := context.WithTimeout(callCtx, attemptTimeout)
		messageInput := []map[string]any{
			{
				"role": "system",
				"content": []map[string]string{
					{
						"type": "input_text",
						"text": systemPrompt,
					},
				},
			},
			{
				"role": "user",
				"content": []map[string]string{
					{
						"type": "input_text",
						"text": userPrompt,
					},
				},
			},
		}
		content, err := cli.callResponsesAPIWithTempFallback(ctxReq, messageInput, model, &temperature, 100, textFormatText)
		if errors.Is(err, errEmptyResponse) {
			// キャッシュを活かすために system/user を分離したまま再試行
			content, err = cli.callResponsesAPIWithTempFallback(ctxReq, messageInput, model, &temperature, 100, textFormatNone)
		}
		if errors.Is(err, errEmptyResponse) {
			// 空応答が続く場合は出力トークン上限を増やして再試行
			content, err = cli.callResponsesAPIWithTempFallback(ctxReq, messageInput, model, &temperature, 200, textFormatNone)
		}
		if isMaxOutputTokensErr(err) {
			content, err = cli.callResponsesAPIWithTempFallback(ctxReq, messageInput, model, &temperature, 200, textFormatText)
		}
		cancel()

		if err == nil && strings.TrimSpace(content) != "" {
			return strings.TrimSpace(content), nil
		}
		if err == nil {
			lastErr = errors.New("empty response from model")
			println("OpenAI API empty content (attempt", attempt, ")")
		} else {
			lastErr = err
			println("OpenAI API error (attempt", attempt, "):", err.Error())
		}

		if stop := waitBeforeRetry(callCtx, lastErr, attempt, maxAttempts); stop {
			if callCtx.Err() != nil {
				return "", wrapCallTimeout(callCtx.Err())
			}
			return "", lastErr
		}
	}

	if lastErr == nil {
		lastErr = errors.New("no response from model")
	}
	return "", lastErr
}

// waitBeforeRetry は次の試行へ進む前の待機を担う。打ち切るべきなら true を返す（#1605）。
//
// 打ち切る条件は3つ。いずれも responsesWithMaxTokens（#1595）で先に入れたものと同じで、
// Responses / ResponsesWithTemperature だけ素の time.Sleep が残っていた。
//
//  1. 429 以外の 4xx。投げ直しても同じ応答になるので待つ意味が無い。
//     5回とも同じ400を踏んでバックオフ分（2+4+8+16+32=62秒）だけ空転していた。
//  2. 最後の試行のあと。待ってから失敗を返すだけで、62秒のうち最後の32秒は完全な無駄。
//  3. 待機中の ctx キャンセル。time.Sleep は ctx を見ないため、学生が画面を
//     閉じてもサーバ側は最大62秒寝ていた。
//
// 判定に isRetryableAPIErr を使わないのは responsesWithMaxTokens と同じ理由で、
// *ResponsesAPIError 以外に false を返すため、ネットワークエラーや60秒タイムアウトの
// 再試行まで止めてしまう。ここでは「API が明示的に 4xx を返した」場合だけ打ち切る。
func waitBeforeRetry(ctx context.Context, lastErr error, attempt, maxAttempts int) bool {
	var apiErr *ResponsesAPIError
	if errors.As(lastErr, &apiErr) && !apiErr.Retryable() {
		return true
	}
	if attempt >= maxAttempts {
		return false // ループ側が終わるので待たない。打ち切りではない
	}
	select {
	case <-ctx.Done():
		return true
	case <-time.After(responsesBackoff(attempt)):
		return false
	}
}

// ResponsesWithMaxTokens は Responses API で出力上限を指定してテキストを取得する。
// 出力形式は強制しない（JSON が欲しいときは ResponsesJSONWithMaxTokens を使う）。
func (cli *Client) ResponsesWithMaxTokens(ctx context.Context, systemPrompt, userPrompt string, temperature float32, maxOutputTokens int, modelOverride ...string) (string, error) {
	return cli.responsesWithMaxTokens(ctx, systemPrompt, userPrompt, temperature, maxOutputTokens, false, modelOverride...)
}

// ResponsesJSONWithMaxTokens は JSON mode（text.format.type=json_object）で呼ぶ。
//
// 素の JSON だけが返るため、コードフェンスや前置きの除去が不要になり、
// 構文として壊れた JSON も返らなくなる（#1583）。
// JSON mode はオプトインにしてある。JSON を期待しない呼び出し
// （面接の質問プラン等）に強制すると出力そのものが変わってしまうため。
//
// 注意: JSON mode はプロンプト（system か user）に "JSON" の語が無いと
// API がエラーを返す。呼び出し側のプロンプトで担保するのが基本だが、
// プロンプト編集で語が落ちても壊れないよう下でも足す（#1595）。
func (cli *Client) ResponsesJSONWithMaxTokens(ctx context.Context, systemPrompt, userPrompt string, temperature float32, maxOutputTokens int, modelOverride ...string) (string, error) {
	// json_object はプロンプトのどこかに "json" の語を要求する。無いだけなら
	// JSON mode 自体は動くので、形式を落として指示遵守率を捨てるのではなく語を足す。
	if !strings.Contains(strings.ToLower(systemPrompt+userPrompt), "json") {
		systemPrompt += "\n出力は JSON のみ。"
	}
	return cli.responsesWithMaxTokens(ctx, systemPrompt, userPrompt, temperature, maxOutputTokens, true, modelOverride...)
}

// responsesBackoff は attempt 回目の失敗後に待つ時間（2,4,8,16秒 + ジッタ）。
// 変数にしてあるのはテストから差し替えて「最後の試行のあとは待たない」ことを
// 実時間ぬきで確かめるため（TestResponsesWithMaxTokens_最後の試行のあとは待たない）。
var responsesBackoff = func(attempt int) time.Duration {
	return time.Duration(1<<attempt)*time.Second + time.Duration(rand.Intn(1000))*time.Millisecond
}

// logTextFormatFallback は text.format を落として試すことを記録する。
//
// これが起きた呼び出しは JSON mode を失っている（＝指示遵守率が 100% から落ちる）
// ので、log だけだと本番で誰も気づけない。Sentry は SENTRY_DSN 未設定なら no-op で、
// 送信時は scrubEvent が Message を300 rune に切る（#1595）。
func logTextFormatFallback(model string, status int, err error) {
	msg := fmt.Sprintf("[openai] model=%s status=%d text.format を落として1度だけ試す: %s", model, status, truncateErrForLog(err))
	log.Print(msg)
	sentry.CaptureMessage(msg)
}

// truncateErrForLog はエラー文を先頭だけに切る。
// ResponsesAPIError.Error() はレスポンス本文を全文含み、リクエストをエコーする
// OpenAI 互換サーバ相手だと履歴書OCR本文（最大30KB）がログへ流れる。
// 上限は observability.scrubEvent と同じ 300 rune に揃えている。
func truncateErrForLog(err error) string {
	const limit = 300
	runes := []rune(strings.TrimSpace(err.Error()))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…(truncated)"
}

func (cli *Client) responsesWithMaxTokens(ctx context.Context, systemPrompt, userPrompt string, temperature float32, maxOutputTokens int, jsonMode bool, modelOverride ...string) (string, error) {
	if err := cli.ensureText(); err != nil {
		return "", err
	}
	userPrompt, err := guardInput(ctx, userPrompt)
	if err != nil {
		return "", err
	}

	model := cli.DefaultModel
	if len(modelOverride) > 0 && modelOverride[0] != "" {
		model = modelOverride[0]
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}

	call := responsesCall{
		input: []map[string]any{
			{
				"role": "system",
				"content": []map[string]string{
					{"type": "input_text", "text": systemPrompt},
				},
			},
			{
				"role": "user",
				"content": []map[string]string{
					{"type": "input_text", "text": userPrompt},
				},
			},
		},
		model:           model,
		temperature:     &temperature,
		maxOutputTokens: maxOutputTokens,
		jsonMode:        jsonMode,
		format:          textFormatNone,
	}
	if jsonMode {
		call.format = textFormatJSON
	}

	callCtx, cancelCall := context.WithTimeout(ctx, responsesMaxTokensCallTimeout)
	defer cancelCall()

	const maxAttempts = 5
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		attemptTimeout, aerr := callAttemptTimeout(callCtx, responsesMaxTokensAttemptCap)
		if aerr != nil {
			return "", wrapCallTimeout(aerr)
		}
		ctxReq, cancel := context.WithTimeout(callCtx, attemptTimeout)
		content, giveUp, err := cli.attemptResponses(ctxReq, &call)
		cancel()
		if giveUp {
			return "", err
		}

		if err == nil && strings.TrimSpace(content) != "" {
			return strings.TrimSpace(content), nil
		}
		if err == nil {
			lastErr = errors.New("empty response from model")
		} else {
			lastErr = err
		}

		// 最後の試行のあとに待つ意味は無い（待ってから失敗を返すだけ）。
		if attempt == maxAttempts {
			break
		}
		// 論理コールの締切か呼び出し側のキャンセルで、バックオフを打ち切る（#1994）。
		select {
		case <-callCtx.Done():
			return "", wrapCallTimeout(callCtx.Err())
		case <-time.After(responsesBackoff(attempt)):
		}
	}

	if lastErr == nil {
		lastErr = errors.New("no response from model")
	}
	return "", lastErr
}

// responsesCall は responsesWithMaxTokens の1つの論理コール。試行をまたいで引き継ぐ状態を持つ。
type responsesCall struct {
	input           []map[string]any
	model           string
	temperature     *float32
	maxOutputTokens int
	// format と jsonMode は、text.format が拒否の原因だと分かった時点で倒す。
	format   string
	jsonMode bool
}

// attemptResponses は試行1回ぶんを行う。その場で行う救済(text.format を落とす、
// 空応答に text を付ける、出力枠を倍にする)を含み、リトライの待機や締切は扱わない。
//
// giveUp が true のときは、投げ直しても同じ結果になる失敗なので、呼び出し側は
// 待たずに err を返す。
func (cli *Client) attemptResponses(ctx context.Context, c *responsesCall) (content string, giveUp bool, err error) {
	call := func(maxOutputTokens int, format string) (string, error) {
		return cli.callResponsesAPIWithTempFallback(ctx, c.input, c.model, c.temperature, maxOutputTokens, format)
	}
	content, err = call(c.maxOutputTokens, c.format)

	// 4xx（429 以外）は投げ直しても同じ結果なので待たずに返す。5回とも同じ400を
	// 踏んでバックオフ分（62秒）だけ空転してから失敗していた（#1595）。
	// 判定は WebSearchJSON と同じ ResponsesAPIError.Retryable() を使う。
	// isRetryableAPIErr は使わない（*ResponsesAPIError 以外に false を返すので、
	// ネットワークエラーや90秒タイムアウトの再試行まで止まってしまう）。
	//
	// ただし text.format を送っていたなら、それ自体が拒否の原因かもしれないので
	// 形式なしで1度だけ確かめる。形式が原因でなければ2回目も同じく失敗するため、
	// 誤って JSON mode を落とす（＝指示遵守率が黙って 0% に戻る）ことが起きない。
	// 逆に2回目が通ったなら、それが形式が原因だった証明になる。
	var apiErr *ResponsesAPIError
	if err != nil && errors.As(err, &apiErr) && !apiErr.Retryable() {
		fatal := err
		if c.format != textFormatNone {
			logTextFormatFallback(c.model, apiErr.StatusCode, err)
			content, err = call(c.maxOutputTokens, textFormatNone)
			if err == nil {
				// 形式が原因だったと確定。以降の試行も形式なしで投げる。
				// jsonMode も倒して「JSON mode である」前提の下のガードと食い違わせない。
				c.format, c.jsonMode, fatal = textFormatNone, false, nil
			}
		}
		if fatal != nil {
			// 返すのは元のエラー。形式なしの2回目は原因の切り分け用でしかない。
			return "", true, fatal
		}
	}
	// 空応答のときに text.format を付け替えて試すのは JSON mode 以外だけ。
	// JSON mode で text を落とすと出力形式の強制も一緒に消えるので、
	// 同じ形式のまま外側のループで再試行させる。
	if !c.jsonMode && errors.Is(err, errEmptyResponse) {
		content, err = call(c.maxOutputTokens, textFormatText)
	}
	if isMaxOutputTokensErr(err) {
		content, err = call(c.maxOutputTokens*2, c.format)
	}
	return content, false, err
}

// ResponsesJSONStreamWithMaxTokens は ResponsesJSONWithMaxTokens と同じ入力・JSON mode で、
// Responses API を stream:true で呼ぶ（SOCAIAGENT-1026）。本文の差分（delta）が届くたびに onDelta を呼び、
// 連結した全文を返す。入力ガード・使用量の記録・出力切れフラグは非ストリームと同じ。
//
// ストリームが失敗したら（接続・非2xx・途中切断・空応答）、既存の非ストリーム関数に1度だけ切り替える。
// 形式落とし・温度の代替・再試行はそちらに任せ、ここには複製しない。
// 切り替え後は onDelta を呼ばない（全文が揃ってから返るため）。
func (cli *Client) ResponsesJSONStreamWithMaxTokens(ctx context.Context, systemPrompt, userPrompt string, temperature float32, maxOutputTokens int, onDelta func(string), modelOverride ...string) (string, error) {
	if onDelta == nil {
		return cli.ResponsesJSONWithMaxTokens(ctx, systemPrompt, userPrompt, temperature, maxOutputTokens, modelOverride...)
	}
	if err := cli.ensureText(); err != nil {
		return "", err
	}
	guarded, err := guardInput(ctx, userPrompt)
	if err != nil {
		return "", err
	}
	if !strings.Contains(strings.ToLower(systemPrompt+guarded), "json") {
		systemPrompt += "\n出力は JSON のみ。"
	}
	model := cli.DefaultModel
	if len(modelOverride) > 0 && modelOverride[0] != "" {
		model = modelOverride[0]
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}

	text, err := cli.streamResponsesJSON(ctx, systemPrompt, guarded, model, temperature, maxOutputTokens, onDelta)
	if err == nil {
		return text, nil
	}
	if ctx.Err() != nil {
		return "", err
	}
	log.Printf("[openai] responses stream failed, falling back to non-stream (stream_fallback=1) model=%s: %s", model, truncateErrForLog(err))
	return cli.ResponsesJSONWithMaxTokens(ctx, systemPrompt, userPrompt, temperature, maxOutputTokens, model)
}

// streamResponsesJSON はストリームを1回だけ読む。再試行はしない。
func (cli *Client) streamResponsesJSON(ctx context.Context, systemPrompt, userPrompt, model string, temperature float32, maxOutputTokens int, onDelta func(string)) (string, error) {
	payload := responsesRequest{
		Model: model,
		Input: []map[string]any{
			{"role": "system", "content": []map[string]string{{"type": "input_text", "text": systemPrompt}}},
			{"role": "user", "content": []map[string]string{{"type": "input_text", "text": userPrompt}}},
		},
		MaxOutputTokens: maxOutputTokens,
		Temperature:     &temperature,
		Text:            map[string]any{"format": map[string]string{"type": textFormatJSON}},
		Stream:          true,
	}
	if isReasoningModel(model) {
		payload.Reasoning = map[string]string{"effort": "low"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, responsesMaxTokensAttemptCap)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cli.BaseURL()+"/responses", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+cli.textKey)
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	resp, err := cli.httpClientFor("text", responsesMaxTokensAttemptCap).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", &ResponsesAPIError{StatusCode: resp.StatusCode, Body: string(b)}
	}

	var sb strings.Builder
	var final *responsesResponse
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		var ev struct {
			Type     string            `json:"type"`
			Delta    string            `json:"delta"`
			Response responsesResponse `json:"response"`
			Message  string            `json:"message"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "response.output_text.delta":
			sb.WriteString(ev.Delta)
			onDelta(ev.Delta)
		case "response.completed", "response.incomplete":
			final = &ev.Response
		case "response.failed", "error":
			return "", fmt.Errorf("responses stream error: %s", ev.Message)
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if final == nil {
		return "", errors.New("responses stream ended without completion")
	}
	text := strings.TrimSpace(sb.String())
	if text == "" {
		return "", errors.New("empty response from responses api (stream)")
	}
	setOutputTruncated(ctx, final.IncompleteDetails.Reason == truncationReasonMaxTokens)
	cli.recordResponsesUsage(ctx, payload, final.Usage, time.Since(start))
	return text, nil
}
