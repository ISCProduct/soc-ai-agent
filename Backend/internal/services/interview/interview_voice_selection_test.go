package interview

import "testing"

func TestTTSVoiceForGenderAndLang(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		gender string
		lang   string
		want   string
	}{
		{name: "male ja uses onyx", gender: "male", lang: "ja", want: "onyx"},
		{name: "male ko uses onyx", gender: "male", lang: "ko", want: "onyx"},
		{name: "male en uses echo", gender: "male", lang: "en", want: "echo"},
		{name: "male uppercase lang uses echo", gender: "male", lang: "EN", want: "echo"},
		{name: "female ja uses shimmer", gender: "female", lang: "ja", want: "shimmer"},
		{name: "invalid gender falls back female", gender: "unknown", lang: "en", want: "shimmer"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ttsVoiceForGenderAndLang(tt.gender, tt.lang)
			if got != tt.want {
				t.Fatalf("ttsVoiceForGenderAndLang(%q, %q) = %q, want %q", tt.gender, tt.lang, got, tt.want)
			}
		})
	}
}

func TestRealtimeVoiceForLangAndGender_EnvOverride(t *testing.T) {
	t.Setenv("OPENAI_REALTIME_VOICE", "alloy")
	if got := realtimeVoiceForLangAndGender("en", "male"); got != "alloy" {
		t.Fatalf("realtimeVoiceForLangAndGender should respect OPENAI_REALTIME_VOICE, got %q", got)
	}
}

func TestRealtimeVoiceForLangAndGender_DefaultSelection(t *testing.T) {
	t.Setenv("OPENAI_REALTIME_VOICE", "")
	if got := realtimeVoiceForLangAndGender("en", "male"); got != "echo" {
		t.Fatalf("realtimeVoiceForLangAndGender(en,male) = %q, want echo", got)
	}
	if got := realtimeVoiceForLangAndGender("ja", "male"); got != "ash" {
		t.Fatalf("realtimeVoiceForLangAndGender(ja,male) = %q, want ash", got)
	}
	if got := realtimeVoiceForLangAndGender("ja", "female"); got != "shimmer" {
		t.Fatalf("realtimeVoiceForLangAndGender(ja,female) = %q, want shimmer", got)
	}
}

// 面接官モデルごとに割り当てた声を使い、割り当てが無ければ性別・言語の声に戻る（SOCAIAGENT-922）。
func TestTTSVoiceForInterviewer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		gender string
		lang   string
		want   string
	}{
		{name: "女性モデルは割り当てた声", gender: "female", lang: "ja", want: "sage"},
		{name: "女性モデルは英語でも同じ声", gender: "female", lang: "en", want: "sage"},
		{name: "男性モデルは割り当てた声", gender: "male", lang: "ja", want: "onyx"},
		{name: "男性モデルは英語でも同じ声", gender: "male", lang: "en", want: "onyx"},
		{name: "性別の無い旧セッションは女性モデルの声", gender: "", lang: "ja", want: "sage"},
		{name: "未登録の値は現行の声", gender: "other", lang: "en", want: "shimmer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ttsVoiceForInterviewer(tt.gender, tt.lang); got != tt.want {
				t.Fatalf("ttsVoiceForInterviewer(%q, %q) = %q, want %q", tt.gender, tt.lang, got, tt.want)
			}
		})
	}
}
