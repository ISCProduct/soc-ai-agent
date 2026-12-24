package openai

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestExtractResponsesText(t *testing.T) {
	parse := func(t *testing.T, raw string) (responsesResponse, []byte) {
		t.Helper()
		var p responsesResponse
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		return p, []byte(raw)
	}

	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr string // 空なら成功。部分一致
	}{
		{
			name: "output_text があればそれを優先する",
			raw:  `{"output_text":"  こんにちは  ","output":[{"content":[{"text":"別の本文"}]}]}`,
			want: "こんにちは",
		},
		{
			name: "output_text が無ければ content を改行でつなぐ",
			raw:  `{"output":[{"content":[{"text":"一行目"},{"text":" 二行目 "}]}]}`,
			want: "一行目\n二行目",
		},
		{
			name:    "error.message があればエラーにする",
			raw:     `{"error":{"message":"quota exceeded"}}`,
			wantErr: "quota exceeded",
		},
		{
			name:    "拒否(refusal)はエラーにする",
			raw:     `{"output":[{"content":[{"refusal":"お答えできません"}]}]}`,
			wantErr: "お答えできません",
		},
		{
			name:    "本文が無く、途中終了の理由があればそれを添える",
			raw:     `{"output":[],"incomplete_details":{"reason":"max_output_tokens"}}`,
			wantErr: "empty response from responses api: max_output_tokens",
		},
		{
			name:    "本文も理由も無ければ、レスポンスの先頭を添える",
			raw:     `{"output":[]}`,
			wantErr: `empty response from responses api: {"output":[]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, raw := parse(t, tt.raw)
			got, err := extractResponsesText(parsed, raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q を含むエラー", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// 空応答のエラーは、呼び出し側(attemptResponses など)が errors.Is(err, errEmptyResponse) で判定する。
// 番兵で包まないと、text.format を付け替えて試す救済が黙って効かなくなる。文言はログ・他パッケージ向けに保つ。
func TestExtractResponsesText_EmptyErrorKeepsMarkerThatRetryLogicMatches(t *testing.T) {
	_, err := extractResponsesText(responsesResponse{}, []byte(`{}`))
	if !errors.Is(err, errEmptyResponse) || !strings.Contains(err.Error(), "empty response from responses api") {
		t.Fatalf("err = %v, 救済の判定に使う番兵と文言を含めること", err)
	}
}

// SOCAIAGENT-1078: 空応答・出力上限は番兵で判定し、Error() の文言は従来どおり。
func TestExtractResponsesText_番兵エラー(t *testing.T) {
	for _, tt := range []struct {
		name      string
		raw       string
		wantMsg   string
		wantMaxTk bool
	}{
		{"上限到達", `{"output":[],"incomplete_details":{"reason":"max_output_tokens"}}`, "empty response from responses api: max_output_tokens", true},
		{"上限以外の途中終了", `{"output":[],"incomplete_details":{"reason":"content_filter"}}`, "empty response from responses api: content_filter", false},
		{"理由なし", `{"output":[]}`, `empty response from responses api: {"output":[]}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var parsed responsesResponse
			if err := json.Unmarshal([]byte(tt.raw), &parsed); err != nil {
				t.Fatal(err)
			}
			_, err := extractResponsesText(parsed, []byte(tt.raw))
			if !errors.Is(err, errEmptyResponse) {
				t.Fatalf("err = %v, errEmptyResponse を包むこと", err)
			}
			if got := errors.Is(err, errMaxOutputTokens); got != tt.wantMaxTk {
				t.Errorf("errors.Is(err, errMaxOutputTokens) = %v, want %v", got, tt.wantMaxTk)
			}
			if err.Error() != tt.wantMsg {
				t.Errorf("Error() = %q, want %q", err.Error(), tt.wantMsg)
			}
		})
	}
}

func TestIsMaxOutputTokensErr(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"番兵", errMaxOutputTokens, true},
		{"包んだ番兵", fmt.Errorf("ctx: %w", fmt.Errorf("%w: %w", errEmptyResponse, errMaxOutputTokens)), true},
		{"API のエラー本文に出る", errors.New("Invalid 'max_output_tokens': integer below minimum value"), true},
		{"無関係のエラー", errors.New("quota exceeded"), false},
		{"上限以外の空応答", fmt.Errorf("%w: %s", errEmptyResponse, "content_filter"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := isMaxOutputTokensErr(tt.err); got != tt.want {
				t.Errorf("isMaxOutputTokensErr(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestExtractResponsesText_SnippetIsCapped(t *testing.T) {
	long := `{"output":[],"pad":"` + strings.Repeat("x", 5000) + `"}`
	_, err := extractResponsesText(responsesResponse{}, []byte(long))
	if err == nil {
		t.Fatal("エラーになるはず")
	}
	if n := len(err.Error()); n > 1100 {
		t.Fatalf("スニペットが長すぎる: %d バイト", n)
	}
}
