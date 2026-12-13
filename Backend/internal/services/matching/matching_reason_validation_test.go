package matching

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/models"
	"Backend/internal/openai"
)

// AI の理由文が長すぎる・入力に無い数字を書いたときは、テンプレートの理由に戻す（SOCAIAGENT-702）。
func TestGenerateMatchReason_出力を検証してテンプレートへ戻す(t *testing.T) {
	t.Setenv("MATCHING_REASON_USE_AI", "true")
	ok := "技術志向が強く、Webサービス開発に挑戦する文化と相性が良さそうです。総合マッチ度は82.5で、成長の機会も期待できます。"
	tests := []struct {
		name         string
		aiText       string
		wantTemplate bool
	}{
		{name: "入力の範囲の文はそのまま使う", aiText: ok},
		{name: "全角数字も入力と照らして通す", aiText: "総合マッチ度は８２.５で、技術志向が活かせそうです。"},
		{name: "長すぎる文はテンプレートへ", aiText: strings.Repeat("あ", matchReasonMaxRunes+1), wantTemplate: true},
		{name: "入力に無い数字（年収など）はテンプレートへ", aiText: "年収600万円が見込め、技術志向が活かせます。", wantTemplate: true},
		{name: "入力に無い全角数字もテンプレートへ", aiText: "従業員３０００名の大企業です。", wantTemplate: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"output_text": tt.aiText})
			}))
			defer srv.Close()
			svc := &MatchingService{aiClient: openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")}
			match := &models.UserCompanyMatch{
				UserID: 1, MatchScore: 82.5, TechnicalMatch: 90,
				Company: models.Company{ID: 1, Name: "テスト株式会社", Industry: "IT", MainBusiness: "Webサービス開発"},
			}
			scores := []models.UserWeightScore{{WeightCategory: "技術志向", Score: 88}}

			got, err := svc.GenerateMatchReason(context.Background(), match, scores)
			if err != nil {
				t.Fatal(err)
			}
			template := BuildMatchReason(match, scores)
			if tt.wantTemplate {
				if got != template {
					t.Errorf("テンプレートに戻っていない: %q", got)
				}
				if match.MatchReasonPromptVersion != "" {
					t.Errorf("テンプレートなのに版が付いた: %q", match.MatchReasonPromptVersion)
				}
			} else if got != strings.TrimSpace(tt.aiText) {
				t.Errorf("AI の文が使われていない: %q", got)
			}
		})
	}
}

// 数字は入力の数字と桁の境界で完全に一致したときだけ通す。部分一致で通すと、入力の 82.5 を根拠に
// 「従業員82名」「年収8万円」が通ってしまう（PR #2517 のレビュー）。
func TestInvalidMatchReason_数字は桁の境界で照合する(t *testing.T) {
	input := "総合マッチ度: 82.5\n技術志向:88\n- 企業名: テスト株式会社（従業員 1,200 名）"
	tests := []struct {
		name   string
		reason string
		want   string
	}{
		{name: "82.5 は 82.5 と一致", reason: "総合マッチ度は82.5です。", want: ""},
		{name: "全角の 82.5 も一致", reason: "総合マッチ度は８２．５です。", want: ""},
		{name: "88 は 88 と一致", reason: "技術志向88が強みです。", want: ""},
		{name: "82 は 82.5 の一部なので不一致", reason: "従業員82名の企業です。", want: "number_not_in_input"},
		{name: "8 は 82.5・88 の一部なので不一致", reason: "年収8万円が見込めます。", want: "number_not_in_input"},
		{name: "5 は 82.5 の小数部なので不一致", reason: "5年で昇進できます。", want: "number_not_in_input"},
		{name: "入力に無い 600 は不一致", reason: "年収600万円が見込めます。", want: "number_not_in_input"},
		// 桁区切りは既存のパターンどおりカンマで別の数字に分かれる。入力も同じに分けて照合するので、同じ書き方なら一致する
		{name: "桁区切りの 1,200 は入力の 1,200 と一致", reason: "従業員1,200名です。", want: ""},
		{name: "桁区切りでない 1200 は不一致", reason: "従業員1200名です。", want: "number_not_in_input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := invalidMatchReason(tt.reason, input); got != tt.want {
				t.Errorf("invalidMatchReason(%q) = %q, want %q", tt.reason, got, tt.want)
			}
		})
	}
}
