package company

import (
	"Backend/internal/companyfetch"
	"Backend/internal/openai"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SearchCompaniesWithOpenAI は企業バリデータが無いときのフォールバック検索。
func SearchCompaniesWithOpenAI(ctx context.Context, client *openai.Client, query string) ([]map[string]string, error) {
	if err := usagectx.CheckAIBudget(ctx); err != nil {
		return nil, err
	}
	systemPrompt := `あなたは日本企業に詳しいアシスタントです。確実に知っている実在の企業のみを回答し、不明な場合は空配列にしてください。推測で企業を作らないでください。`
	userPrompt := BuildWebSearchUserPrompt(query)

	ctxTimeout, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	ctxTimeout = usagectx.WithFeature(ctxTimeout, usagectx.FeatureCompanySearch)
	text, err := client.ChatCompletionJSON(ctxTimeout, systemPrompt, userPrompt, 0.2, 500, companyfetch.ExtractModel())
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

// BuildWebSearchUserPrompt は企業のWEB検索のユーザープロンプトを組み立てる。
//
// /api/companies/web-search は未認証（レート制限のみ）なので、検索キーワードは
// 誰でも書ける非信頼データとして囲む（#1636）。囲まないと「推測で企業を作らない」
// という system 指示を上書きして架空の企業を出させられる。
func BuildWebSearchUserPrompt(query string) string {
	return fmt.Sprintf(
		`次の検索キーワードに合致する日本の企業を最大5件挙げてください。キーワードと一致する企業が実在する場合は必ず最初に含めてください。以下のJSON形式のみで返してください。余分な説明は不要です。
{"results":[{"name":"企業名","description":"事業内容の1行説明"}]}

%s`,
		shared.WrapUntrustedText(query, "検索キーワード"),
	)
}
