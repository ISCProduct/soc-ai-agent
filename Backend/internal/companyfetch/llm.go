package companyfetch

import (
	"Backend/internal/openai"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"fmt"
	"strings"
)

// LLM は企業情報パイプライン用の OpenAI ラッパ。
type LLM struct {
	Client *openai.Client
	Search CompanySearchProvider // 未設定時は OpenAI Search Lite
	Budget SearchBudget          // 任意。設定時は Search 前に月次予算を検査する
}

// NewLLM は Client と env 由来の Search Provider を束ねる。
// 予算ガードは SetSearchBudget / LLM.Budget で後から注入する。
func NewLLM(client *openai.Client) *LLM {
	return &LLM{
		Client: client,
		Search: NewSearchProviderFromEnv(client),
	}
}

// ExtractJSON は与えられたテキスト前提のプロンプトから JSON を抽出する（Extract モデル）。
func (l *LLM) ExtractJSON(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (text string, model string, err error) {
	if l == nil || l.Client == nil {
		return "", "", fmt.Errorf("openai client is nil")
	}
	if maxTokens <= 0 {
		maxTokens = 600
	}
	model = ExtractModel()
	// スキーマ付きと同じく、機能名が無ければ company_parse を付け、呼び出し元の機能名は保つ（SOCAIAGENT-894、#3063 のレビュー）
	ctx = usagectx.WithDefaultFeature(ctx, usagectx.FeatureCompanyParse)
	text, err = l.Client.ChatCompletionJSON(ctx, systemPrompt, userPrompt, 0.2, maxTokens, model)
	return text, model, err
}

// ExtractJSONWithSchema は JSON Schema を強制して抽出する（Structured Outputs）。
// スキーマ非対応のモデルでは JSON mode へ落ちるため、呼び出し側の検証は外さないこと。
func (l *LLM) ExtractJSONWithSchema(ctx context.Context, systemPrompt, userPrompt string, maxTokens int, schema *openai.ResponseSchema) (text string, model string, err error) {
	if l == nil || l.Client == nil {
		return "", "", fmt.Errorf("openai client is nil")
	}
	if maxTokens <= 0 {
		maxTokens = 600
	}
	model = ExtractModel()
	// AI 費用の記録で feature=unknown にならないよう、機能名が無ければ company_parse を付ける（SOCAIAGENT-894）
	ctx = usagectx.WithDefaultFeature(ctx, usagectx.FeatureCompanyParse)
	text, err = l.Client.ChatCompletionWithSchema(ctx, systemPrompt, userPrompt, 0.2, maxTokens, schema, model)
	return text, model, err
}

// SearchLiteJSON は月次予算チェック後、CompanySearchProvider 経由で検索する（既定: OpenAI Search Lite）。
func (l *LLM) SearchLiteJSON(ctx context.Context, userPrompt string, maxTokens int) (text string, model string, err error) {
	if l == nil {
		return "", "", fmt.Errorf("openai client is nil")
	}
	if l.Budget != nil {
		if err := l.Budget.AllowSearch(); err != nil {
			return "", "", err
		}
	}
	if maxTokens <= 0 {
		maxTokens = 1200
	}
	provider := l.ensureProvider()
	if provider == nil {
		return "", "", fmt.Errorf("search provider is nil")
	}
	// 機能名が無ければ company_search を付ける。呼び出し元が付けた機能名（company_crawl など）は保つ（SOCAIAGENT-894）
	ctx = usagectx.WithDefaultFeature(ctx, usagectx.FeatureCompanySearch)
	return provider.Search(ctx, userPrompt, maxTokens)
}

// SearchJSON は互換のため残す。企業情報パイプラインでは SearchLiteJSON を使うこと。
func (l *LLM) SearchJSON(ctx context.Context, userPrompt string, maxTokens int) (text string, model string, err error) {
	return l.SearchLiteJSON(ctx, userPrompt, maxTokens)
}

// SearchLiteThenParse は安価 Search → Parse の 2 段構成（高額な deep search なし）。
// SearchLiteThenParseWithSchema は検索結果のパース段でスキーマを強制する。
// 検索そのものは自由テキストのままで、構造化するのはパース時だけでよい。
func (l *LLM) SearchLiteThenParseWithSchema(ctx context.Context, searchPrompt, parseSystem, parseUserPrefix string, parseMaxTokens int, schema *openai.ResponseSchema) (jsonText string, modelsUsed string, err error) {
	searchText, searchModel, err := l.SearchLiteJSON(ctx, searchPrompt, 1500)
	if err != nil {
		return "", "", fmt.Errorf("web search failed: %w", err)
	}
	if strings.TrimSpace(searchText) == "" {
		return "", "", fmt.Errorf("web search returned empty")
	}

	parseUser := buildParseUser(parseUserPrefix, searchText)
	parsed, parseModel, err := l.ParseJSONWithSchema(ctx, parseSystem, parseUser, parseMaxTokens, schema)
	if err != nil {
		return "", searchModel, err
	}
	return parsed, searchModel + "+" + parseModel, nil
}

func (l *LLM) SearchLiteThenParse(ctx context.Context, searchPrompt, parseSystem, parseUserPrefix string, parseMaxTokens int) (jsonText string, modelsUsed string, err error) {
	searchText, searchModel, err := l.SearchLiteJSON(ctx, searchPrompt, 1500)
	if err != nil {
		return "", "", fmt.Errorf("web search failed: %w", err)
	}
	if strings.TrimSpace(searchText) == "" {
		return "", "", fmt.Errorf("web search returned empty")
	}

	parseUser := buildParseUser(parseUserPrefix, searchText)
	parsed, parseModel, err := l.ParseJSON(ctx, parseSystem, parseUser, parseMaxTokens)
	if err != nil {
		return "", searchModel, err
	}
	return parsed, searchModel + "+" + parseModel, nil
}

// SearchThenParse は SearchLiteThenParse のエイリアス（deep search は使わない）。
func (l *LLM) SearchThenParse(ctx context.Context, searchPrompt, parseSystem, parseUserPrefix string, parseMaxTokens int) (jsonText string, modelsUsed string, err error) {
	return l.SearchLiteThenParse(ctx, searchPrompt, parseSystem, parseUserPrefix, parseMaxTokens)
}

// ParseJSON は Parse モデルで JSON 化する。
// ParseJSONWithSchema は JSON Schema を強制してパースする。
func (l *LLM) ParseJSONWithSchema(ctx context.Context, systemPrompt, userPrompt string, maxTokens int, schema *openai.ResponseSchema) (text string, model string, err error) {
	if l == nil || l.Client == nil {
		return "", "", fmt.Errorf("openai client is nil")
	}
	if maxTokens <= 0 {
		maxTokens = 600
	}
	model = ParseModel()
	// スキーマ指定のパースも、機能名が無ければ company_parse を付ける（SOCAIAGENT-894）
	ctx = usagectx.WithDefaultFeature(ctx, usagectx.FeatureCompanyParse)
	text, err = l.Client.ChatCompletionWithSchema(ctx, systemPrompt, userPrompt, 0.2, maxTokens, schema, model)
	return text, model, err
}

func (l *LLM) ParseJSON(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (text string, model string, err error) {
	if l == nil || l.Client == nil {
		return "", "", fmt.Errorf("openai client is nil")
	}
	if maxTokens <= 0 {
		maxTokens = 600
	}
	model = ParseModel()
	// スキーマ付きと同じく、呼び出し元の機能名は保つ。上書きすると、検索は呼び出し元の機能名・パースは company_parse と
	// 同じ処理の費用が2つに分かれる（オンデマンド補完で起きていた。#3063 のレビュー）
	ctx = usagectx.WithDefaultFeature(ctx, usagectx.FeatureCompanyParse)
	text, err = l.Client.ChatCompletionJSON(ctx, systemPrompt, userPrompt, 0.2, maxTokens, model)
	return text, model, err
}

// ExtractJSONObject はレスポンス文字列から最初の JSON オブジェクト部分を切り出す。
func ExtractJSONObject(text string) (string, error) {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start == -1 || end == -1 || end <= start {
		return "", fmt.Errorf("no valid JSON object found")
	}
	return text[start : end+1], nil
}

// buildParseUser はパース段のユーザープロンプトを組み立てる。
//
// 検索結果は外部サイトの文章そのものなので非信頼データとして囲む（#1636）。
// SearchLiteThenParse* を通る全経路（企業情報・求人・技術スタック等）にここ1箇所で効く。
// 切り詰めは囲む前に行う（囲んだ後に切ると閉じの区切りが落ちる）。
func buildParseUser(parseUserPrefix, searchText string) string {
	return parseUserPrefix + "\n\n---\n検索結果:\n" + shared.WrapUntrustedText(TrimText(searchText, 2000), "検索結果")
}
