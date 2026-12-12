package chat

import (
	"Backend/domain/repository"
	"Backend/internal/logsafe"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// JobCategoryValidator 職種判定サービス
type JobCategoryValidator struct {
	aiClient        *openai.Client
	jobCategoryRepo repository.JobCategoryRepository
}

func NewJobCategoryValidator(aiClient *openai.Client, jobCategoryRepo repository.JobCategoryRepository) *JobCategoryValidator {
	return &JobCategoryValidator{
		aiClient:        aiClient,
		jobCategoryRepo: jobCategoryRepo,
	}
}

// JobValidationResult 職種判定結果
type JobValidationResult struct {
	IsValid            bool                 `json:"is_valid"`
	MatchedCategories  []models.JobCategory `json:"matched_categories"`
	SuggestedQuestion  string               `json:"suggested_question"`
	NeedsClarification bool                 `json:"needs_clarification"`
}

// ValidateJobCategory ユーザーの職種回答を判定
func (v *JobCategoryValidator) ValidateJobCategory(ctx context.Context, userAnswer string) (*JobValidationResult, error) {
	return v.ValidateJobCategoryWithQuestion(ctx, userAnswer, "")
}

// ValidateJobCategoryWithQuestion は直前に提示した質問文を添えて判定する。
//
// 番号だけの回答は、その質問に並んでいた選択肢に対して解釈する必要がある。
// 大分類のマスタ順で解釈すると、小分類の選択肢に答えた番号を取り違える
// （「開発系エンジニア」→ 小分類 1.ソフトウェア / 2.Web / 3.データ と聞かれて
// 「2」と答えた学生が、大分類の2番目である「営業」として登録されていた）。
func (v *JobCategoryValidator) ValidateJobCategoryWithQuestion(
	ctx context.Context, userAnswer, presentedQuestion string,
) (*JobValidationResult, error) {
	normalizedAnswer, err := v.normalizeNumericAnswer(ctx, userAnswer, presentedQuestion)
	if err != nil {
		return nil, fmt.Errorf("failed to normalize numeric answer: %w", err)
	}
	userAnswer = normalizedAnswer

	// 1. すべての職種を取得
	allCategories, err := v.jobCategoryRepo.FindAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get job categories: %w", err)
	}

	// 2. 職種リストをJSON形式に変換
	categoryList := make([]map[string]any, 0)
	for _, cat := range allCategories {
		categoryList = append(categoryList, map[string]any{
			"id":   cat.ID,
			"name": cat.Name,
			"code": cat.Code,
		})
	}
	categoryJSON, _ := json.Marshal(categoryList)

	// 3. AIで判定
	prompt := fmt.Sprintf(`あなたは職種判定の専門家です。
ユーザーが回答した職種が、以下の職種リストのどれに該当するかを判定してください。

## ユーザーの回答
%s

## 利用可能な職種リスト
%s

## 判定ルール

### 1. 明確に該当する場合
ユーザーの回答が職種リストのいずれかに明確に該当する場合：
- is_valid: true
- matched_ids: [該当する職種のID（最大3つまで）]
- needs_clarification: false

勤務地・事業分野・年収など他の希望が同じ文に混ざっていても、職種が読み取れるなら明確に該当とする。
職種以外の希望を確認し直すために needs_clarification にしない。

例:
回答「エンジニア」→ エンジニア関連の職種にマッチ
回答「営業」→ 営業関連の職種にマッチ
回答「東京でWebエンジニアとして働きたい」→ Webエンジニア等にマッチ（勤務地が混ざっていても聞き直さない）

### 2. 曖昧または複数の可能性がある場合
ユーザーの回答が複数の職種に該当しうる、または曖昧な場合：
- is_valid: false
- matched_ids: [候補となる職種のID（3〜5個）]
- needs_clarification: true
- suggested_question: 選択肢を提示する質問文

例:
回答「IT系」→ エンジニア、Webエンジニア、データエンジニアなど複数候補
回答「営業系」→ 法人営業、個人営業など

### 3. 該当しない・わからない場合
ユーザーの回答が職種リストにない、または「わからない」等の場合：
- is_valid: false
- matched_ids: []
- needs_clarification: true
- suggested_question: 最適な職種を分析するための質問文（好みや得意なことを聞く）

例:
回答「まだ決めていない」→ どんな活動が好きかを聞く
回答「わからない」→ 具体的な選択肢で興味の方向性を聞く

## 出力形式（JSON）
{
  "is_valid": true/false,
  "matched_ids": [1, 2, 3],
  "needs_clarification": true/false,
  "suggested_question": "選択肢を提示する質問文"
}

## 質問文の作成ガイドライン
- 新卒学生向けの優しい表現
- 3〜5個の選択肢を提示
- 「どれに興味がありますか？」「どれが近いですか？」など
- 選択肢は具体的に列挙
- 職種未決定の場合は「好きな作業のタイプ」を聞く

例:
「以下のうち、どの職種に興味がありますか？
1. エンジニア（プログラミング、開発）
2. 営業（顧客対応、提案）
3. マーケティング（企画、分析）
4. 人事（採用、育成）
5. まだ決めていない」

「まだ決めていない場合、どんな作業が好きですか？
A) 人と話したり調整する
B) 数字やデータを分析する
C) ものづくりや工夫を考える
D) 調べてまとめる」

JSONのみを返してください。説明は不要です。`, answerForPrompt(userAnswer), string(categoryJSON))

	responseText, err := v.aiClient.Responses(usagectx.WithFeature(ctx, usagectx.FeatureChatQuestion), prompt)
	if err != nil {
		return nil, fmt.Errorf("AI validation failed: %w", err)
	}

	// 4. AI応答をパース
	var aiResponse struct {
		IsValid            bool   `json:"is_valid"`
		MatchedIDs         []uint `json:"matched_ids"`
		NeedsClarification bool   `json:"needs_clarification"`
		SuggestedQuestion  string `json:"suggested_question"`
	}

	// JSONのみを抽出（```json ... ``` を除去）
	cleanJSON := strings.TrimSpace(responseText)
	if strings.HasPrefix(cleanJSON, "```json") {
		cleanJSON = strings.TrimPrefix(cleanJSON, "```json")
		cleanJSON = strings.TrimSuffix(cleanJSON, "```")
		cleanJSON = strings.TrimSpace(cleanJSON)
	} else if strings.HasPrefix(cleanJSON, "```") {
		cleanJSON = strings.TrimPrefix(cleanJSON, "```")
		cleanJSON = strings.TrimSuffix(cleanJSON, "```")
		cleanJSON = strings.TrimSpace(cleanJSON)
	}

	if err := json.Unmarshal([]byte(cleanJSON), &aiResponse); err != nil {
		// 応答の本文は返さない（呼び出し元がログに出す。応答が回答を引用していると、学生の入力がログに残る）
		return nil, fmt.Errorf("failed to parse AI response (chars=%d): %w", logsafe.Chars(responseText), err)
	}

	// 5. マッチした職種の詳細を取得。IDごとに問い合わせると、候補の数だけ往復する。
	matchedCategories, err := v.loadMatchedCategories(ctx, aiResponse.MatchedIDs)
	if err != nil {
		return nil, err
	}

	return &JobValidationResult{
		IsValid:            aiResponse.IsValid,
		MatchedCategories:  matchedCategories,
		SuggestedQuestion:  aiResponse.SuggestedQuestion,
		NeedsClarification: aiResponse.NeedsClarification,
	}, nil
}

// loadMatchedCategories は候補IDを1回で読み、依頼された順に並べる。
// マスタに無いIDは飛ばす。同じIDが複数回あれば、その回数だけ返す。
func (v *JobCategoryValidator) loadMatchedCategories(ctx context.Context, ids []uint) ([]models.JobCategory, error) {
	if len(ids) == 0 {
		return []models.JobCategory{}, nil
	}
	rows, err := v.jobCategoryRepo.FindByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to load matched job categories: %w", err)
	}
	byID := make(map[uint]models.JobCategory, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	matched := make([]models.JobCategory, 0, len(ids))
	for _, id := range ids {
		row, ok := byID[id]
		if !ok {
			continue
		}
		matched = append(matched, row)
	}
	return matched, nil
}

// normalizeNumericAnswer は番号だけの回答を職種名へ置き換える。
//
// 解釈の基準は「利用者が直前に見た選択肢」。presentedQuestion があれば、
// 番号は必ずその選択肢に対して当てる。大分類のマスタ順は使わない。
//
// 大分類の一覧に当てるのは質問文が無いときだけ。初回の職種選択は
// GenerateJobSelectionQuestion が大分類をその順で並べるので、
// 質問文があるならそちらを解析すれば同じ結果になる。
func (v *JobCategoryValidator) normalizeNumericAnswer(ctx context.Context, userAnswer, presentedQuestion string) (string, error) {
	trimmed := strings.TrimSpace(normalizeOptionText(userAnswer))
	if trimmed == "" {
		return userAnswer, nil
	}

	choice, err := strconv.Atoi(trimmed)
	if err != nil || choice <= 0 {
		return userAnswer, nil
	}

	if strings.TrimSpace(presentedQuestion) != "" {
		// 質問を提示している以上、番号はその選択肢に対する回答。
		// 拾えたらそれを使い、拾えなくても大分類マスタには当てない。
		//
		// ここでマスタに落とすと、選択肢の書式が変わった（LLM の出力は
		// 一定ではない）だけで元の不具合に戻る。判定できないときは
		// 原文のまま AI へ渡し、必要なら聞き直させるほうが安全。
		if options := ExtractPresentedOptions(presentedQuestion); len(options) > 0 {
			if name := OptionForChoice(options, choice); name != "" {
				return name, nil
			}
		}
		return userAnswer, nil
	}

	// 質問文が無い場合だけ大分類の一覧に当てる。履歴が空の初回など、
	// 画面側が独自に一覧を出しているケースを想定している。
	topCategories, err := v.jobCategoryRepo.GetTopCategories(ctx)
	if err != nil {
		return "", err
	}

	if choice <= len(topCategories) {
		return topCategories[choice-1].Name, nil
	}
	if choice == len(topCategories)+1 {
		return "まだ決めていない", nil
	}
	return userAnswer, nil
}

// NormalizeNumericAnswer is an exported wrapper for normalizeNumericAnswer for use in external tests.
func (v *JobCategoryValidator) NormalizeNumericAnswer(ctx context.Context, userAnswer, presentedQuestion string) (string, error) {
	return v.normalizeNumericAnswer(ctx, userAnswer, presentedQuestion)
}

// GenerateJobSelectionQuestion 職種選択の質問を生成
func (v *JobCategoryValidator) GenerateJobSelectionQuestion(ctx context.Context) (string, error) {
	// 主要な職種カテゴリを取得
	topCategories, err := v.jobCategoryRepo.GetTopCategories(ctx)
	if err != nil {
		return "", err
	}

	question := "どの職種に興味がありますか？以下から選んでください：\n\n"
	for i, cat := range topCategories {
		question += fmt.Sprintf("%d. %s\n", i+1, cat.Name)
	}
	question += fmt.Sprintf("%d. まだ決めていない\n", len(topCategories)+1)
	question += "\n番号で答えても、職種名で答えても構いません。"

	return question, nil
}

// answerForPrompt は回答を参照データとして区切って返す（SOCAIAGENT-657）。空の回答は区切りが付かず
// 見出しの下が空になるので、「（回答なし）」と書く（以前の「」で囲んだ形と同じく、回答が空であることを伝える）。
func answerForPrompt(answer string) string {
	if wrapped := shared.WrapUntrustedText(answer, "ユーザーの回答"); wrapped != "" {
		return wrapped
	}
	return "（回答なし）"
}
