package aibench

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"Backend/internal/ragclient"
)

// esTarget は ES添削（RAG の POST /es/review）を評価する。
//
// Go からプロンプトを再現せず HTTP で叩くのは、プロンプトが Python 側
// (rag/services/es_review.py) にあるため。Go に写すと本番と別物を測る。
// そのため RAG サービスの起動が必須で、起動していないと評価できない。
type esTarget struct {
	baseURL string
	model   string
}

// esReviewResponse は /es/review のレスポンス（rag/models.py の ESReviewResponse）。
//
// ポインタ型にしているキーは「モデルが返さなかった」と「null を返した」を
// 区別するため。company_fit_score は企業情報が無いとき null が正しい（#1524）。
type esReviewResponse struct {
	SpecificityScore   *int    `json:"specificity_score"`
	StarScore          *int    `json:"star_score"`
	CompanyFitScore    *int    `json:"company_fit_score"`
	LengthBalanceScore *int    `json:"length_balance_score"`
	Feedback           string  `json:"feedback"`
	ImprovedText       string  `json:"improved_text"`
	CompanyStrategy    *string `json:"company_strategy"`
	// RAG が足し上げた実トークン。作り直し（3回目）もここに入る。
	// 公開APIは転送前に usage を落とすので、ハーネスは /es/review を直接見る。
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		Calls            int `json:"calls"`
		// ByModel はモデルごとの内訳（SOCAIAGENT-559）。改善文を軽量のモデルにした分のコストを測るのに使う
		ByModel []struct {
			Model            string `json:"model"`
			PromptTokens     int    `json:"prompt_tokens"`
			CompletionTokens int    `json:"completion_tokens"`
			Calls            int    `json:"calls"`
		} `json:"by_model"`
	} `json:"usage"`
}

// ES添削の指示遵守の許容範囲。
//
// プロンプトは feedback を「400字程度」、improved_text を元の110〜130%と
// 字数で指示している（#1606）。「程度」なので幅を持たせるが、幅の根拠を
// ここに書いておく。数字を動かすと遵守率も動くため、実行間で比較するには
// 固定されていることが前提。比率そのものは Observation に残す。
const (
	esFeedbackMinChars = 250 // 400字の約6割。これ未満は助言として薄い
	esFeedbackMaxChars = 700 // 400字の約1.75倍。これ以上は読まれない
	esImprovedMinRatio = 1.00
	esImprovedMaxRatio = 1.45
)

func newESTarget(modelOverride string) (Target, error) {
	base := strings.TrimSpace(os.Getenv("RAG_REVIEW_URL"))
	if base == "" {
		return nil, fmt.Errorf("ES添削の評価には RAG_REVIEW_URL が必要です（make rag-up で起動し、RAG_REVIEW_URL=http://localhost:9000 を設定）")
	}
	base = strings.TrimRight(base, "/")
	t := &esTarget{baseURL: base, model: strings.TrimSpace(modelOverride)}
	if t.model == "" {
		// モデル名は RAG コンテナの OPENAI_CHAT_MODEL で決まるため、
		// /health から実際の値を取る。取れないまま推測で埋めると、
		// 結果に残るモデル名が嘘になりコスト・比較の前提が崩れる。
		m, err := fetchRAGChatModel(base)
		if err != nil {
			return nil, fmt.Errorf("RAG のモデル名を取得できませんでした（-model で明示するか RAG を起動してください）: %w", err)
		}
		t.model = m
	}
	return t, nil
}

// fetchRAGChatModel は RAG の /health から ES添削に使われるモデル名を取る。
func fetchRAGChatModel(baseURL string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, baseURL+"/health", nil)
	if err != nil {
		return "", err
	}
	ragclient.SetAuthHeader(req)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var parsed struct {
		ChatModel string `json:"chat_model"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}
	if strings.TrimSpace(parsed.ChatModel) == "" {
		return "", fmt.Errorf("/health に chat_model がありません（RAG が古い可能性）")
	}
	return parsed.ChatModel, nil
}

func (t *esTarget) Name() string     { return TargetES }
func (t *esTarget) Model() string    { return t.model }
func (t *esTarget) Endpoint() string { return t.baseURL + "/es/review" }

// EstimateTokens は usage が無いときの事前概算。
//
// ES添削は #1521 で2回の呼び出しに分割されている（評価＋改善文）。
// 入力はどちらもES本文を含むので2倍、出力は評価の約900字と改善文の約130%で見る。
// 短い改善文の作り直し（#1606 の3回目）はここには含めない。実数はレスポンスの
// usage を evaluateESResponse が読む。
func (t *esTarget) EstimateTokens(c Case) (int, int) {
	es := ApproxTokensJA(c.Input.ESText)
	// 600 はプロンプト定型文ぶん（2回合計）の概算。
	return es*2 + 600, 900 + int(float64(es)*1.3)
}

func (t *esTarget) Run(ctx context.Context, c Case) Observation {
	o := newObservation(c)
	payload := map[string]string{
		"es_text":       c.Input.ESText,
		"question_type": c.Input.QuestionType,
		"company_name":  c.Input.CompanyName,
	}
	header := map[string]string{}
	if tok := strings.TrimSpace(os.Getenv("RAG_INTERNAL_TOKEN")); tok != "" {
		header[ragclient.InternalTokenHeader] = tok
	}
	start := time.Now()
	status, body, err := postJSON(ctx, t.Endpoint(), payload, header)
	o.LatencyMS = time.Since(start).Milliseconds()

	// トークン数は RAG のレスポンスに含まれないため概算になる。
	o.TokensEstimated = true
	o.PromptTokens, o.CompletionTokens = t.EstimateTokens(c)

	if err != nil {
		// RAG へ到達できていない。品質ではないので計測対象から外す。
		o.Broken, o.BrokenReason, o.Error = true, BrokenNetwork, err.Error()
		return o
	}
	return evaluateESResponse(o, c, status, body)
}

// isESOutputUnusable は、採点の出力が2回とも使えなかったときの 422（SOCAIAGENT-662）かを返す。
// 呼び出しの失敗ではなくモデルの出力の問題なので、壊れた出力として数える。
// detail を読んでから、rag/services/es_review.py の _INVALID_REVIEW_OUTPUT_MESSAGE の一部で照合する
// （isESOutputTruncated と同じ書き方）。文言を変えるときは、Python 側と target_eval_test.go の両方を合わせる。
func isESOutputUnusable(body []byte) bool {
	var response struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return false
	}
	return strings.Contains(response.Detail, "使える形で受け取れませんでした")
}

// evaluateESResponse は /es/review のレスポンスを指標へ落とす（純粋関数）。
//
// ステータスコードで破損理由を分けている。es_review.py は 422 を、入力の検証エラー、出力上限への到達
// （再試行しても届いた場合）、採点の出力が2回とも使えなかったときに返し、それ以外の失敗は 500 を返す。
func evaluateESResponse(o Observation, c Case, status int, body []byte) Observation {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		// RAG_INTERNAL_TOKEN の未設定・不一致。品質ではなく設定の問題なので
		// 破損率に混ぜず、実行を打ち切らせる。
		o.Broken, o.BrokenReason, o.Fatal = true, BrokenCallFailed, true
		o.Error = fmt.Sprintf("RAGが認証を拒否しました（HTTP %d）。RAG_INTERNAL_TOKEN を確認してください", status)
		return o
	case status == http.StatusUnprocessableEntity:
		reason := BrokenCallFailed
		if isFastAPIValidationError(body) {
			reason = BrokenValidation
		} else if isESOutputTruncated(body) {
			reason = BrokenTruncated
		} else if isESOutputUnusable(body) {
			reason = BrokenSchema
		}
		o.Broken, o.BrokenReason, o.Error = true, reason, snippet(body)
		return o
	case status != http.StatusOK:
		reason := BrokenCallFailed
		// 500 の detail に JSON 解析の失敗が出ていれば JSON不正として数える。
		if strings.Contains(strings.ToLower(string(body)), "json") {
			reason = BrokenJSONInvalid
		}
		o.Broken, o.BrokenReason, o.Error = true, reason, snippet(body)
		return o
	}

	var resp esReviewResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		o.Broken, o.BrokenReason, o.Error = true, BrokenJSONInvalid, err.Error()
		return o
	}
	// 概算のまま残すと、長文ほど起きる3回目の呼び出しがコストから抜ける。
	if resp.Usage != nil && (resp.Usage.PromptTokens > 0 || resp.Usage.CompletionTokens > 0) {
		o.PromptTokens = resp.Usage.PromptTokens
		o.CompletionTokens = resp.Usage.CompletionTokens
		o.TokensEstimated = false
		for _, m := range resp.Usage.ByModel {
			if m.Model == "" || (m.PromptTokens == 0 && m.CompletionTokens == 0) {
				continue
			}
			if o.TokensByModel == nil {
				o.TokensByModel = map[string]ModelTokens{}
			}
			t := o.TokensByModel[m.Model]
			t.PromptTokens += m.PromptTokens
			t.CompletionTokens += m.CompletionTokens
			o.TokensByModel[m.Model] = t
		}
	}
	// null は RAG が採点を1回やり直しても数値にできなかった（測れなかった）評価（SOCAIAGENT-662）。
	// 評価の品質としては壊れた出力と同じに数える。
	if resp.SpecificityScore == nil || resp.StarScore == nil || resp.LengthBalanceScore == nil {
		o.Broken, o.BrokenReason, o.Error = true, BrokenSchema, "スコアが欠けているか測れなかった（null）"
		return o
	}
	if strings.TrimSpace(resp.Feedback) == "" || strings.TrimSpace(resp.ImprovedText) == "" {
		o.Broken, o.BrokenReason, o.Error = true, BrokenSchema, "feedback または improved_text が空"
		return o
	}

	// スコアは3軸の平均。company_fit_score は企業情報が無いと null になるので混ぜない。
	raw := float64(*resp.SpecificityScore+*resp.StarScore+*resp.LengthBalanceScore) / 3
	o.RawScore = raw
	o.Score = (raw - 1) / 9 // 1〜10 を 0〜1 へ
	// 軸別の点を残し、同一入力でのゆらぎを軸ごとに見られるようにする（SOCAIAGENT-699）
	o.AxisScores = map[string]float64{
		"specificity_score":    float64(*resp.SpecificityScore),
		"star_score":           float64(*resp.StarScore),
		"length_balance_score": float64(*resp.LengthBalanceScore),
	}
	if resp.CompanyFitScore != nil {
		o.AxisScores["company_fit_score"] = float64(*resp.CompanyFitScore)
	}

	if n := runeLen(resp.Feedback); n < esFeedbackMinChars || n > esFeedbackMaxChars {
		o.Violations = append(o.Violations, "feedback_length")
	}
	if src := runeLen(c.Input.ESText); src > 0 {
		improved := runeLen(resp.ImprovedText)
		ratio := float64(improved) / float64(src)
		o.ImprovedChars = improved
		o.ImprovedTextRatio = ratio
		if ratio < esImprovedMinRatio || ratio > esImprovedMaxRatio {
			o.Violations = append(o.Violations, "improved_text_ratio")
		}
	}
	// 企業情報が無いときに企業評価を出さない（#1524）。
	if strings.TrimSpace(c.Input.CompanyName) == "" {
		if resp.CompanyFitScore != nil {
			o.Violations = append(o.Violations, "company_fit_without_context")
		}
		if resp.CompanyStrategy != nil && strings.TrimSpace(*resp.CompanyStrategy) != "" {
			o.Violations = append(o.Violations, "company_strategy_without_context")
		}
	}
	return o
}

func isFastAPIValidationError(body []byte) bool {
	var response struct {
		Detail []struct {
			Type string `json:"type"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(body, &response); err != nil || len(response.Detail) == 0 {
		return false
	}
	for _, issue := range response.Detail {
		if issue.Type == "" {
			return false
		}
	}
	return true
}

func isESOutputTruncated(body []byte) bool {
	var response struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return false
	}
	return strings.Contains(response.Detail, "最後まで生成できませんでした") ||
		strings.Contains(response.Detail, "文字数を減らしてお試しください") ||
		strings.Contains(response.Detail, "文字数上限を緩めるか")
}
