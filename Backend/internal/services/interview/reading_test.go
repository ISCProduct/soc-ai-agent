package interview

import (
	"strings"
	"testing"
)

func TestBuildAIReading(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []ReadingPhrase
	}{
		{
			name: "空文字",
			in:   "",
			want: nil,
		},
		{
			name: "空白のみ",
			in:   "   ",
			want: nil,
		},
		{
			name: "句読点で区切る",
			in:   "本日は、よろしくお願いします。",
			want: []ReadingPhrase{
				// 「は」助詞は辞書により ハ / ワ のどちらか
				{Kana: "ホンジツ", Pause: true},
				{Kana: "ヨロシクオネガイシマス", Pause: true},
			},
		},
		{
			name: "英字は疑問符に置き換える",
			in:   "SPIの対策を教えてください。",
			want: nil, // 中身は下で部分検証
		},
		{
			name: "数字を含む",
			in:   "3つの経験を教えてください。",
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildAIReading(tt.in)
			switch tt.name {
			case "英字は疑問符に置き換える":
				if len(got) == 0 {
					t.Fatal("句が1つ以上必要")
				}
				joined := ""
				for _, p := range got {
					joined += p.Kana
				}
				if !strings.Contains(joined, "？") {
					t.Fatalf("英字区間が？になっていない: %#v", got)
				}
				if !got[len(got)-1].Pause {
					t.Fatalf("末尾句読点の pause が true ではない: %#v", got)
				}
			case "数字を含む":
				if len(got) == 0 {
					t.Fatal("句が1つ以上必要")
				}
				joined := ""
				for _, p := range got {
					joined += p.Kana
				}
				if !strings.Contains(joined, "？") && !strings.Contains(joined, "サン") && !strings.Contains(joined, "ミッツ") {
					// 数字は読みか？のどちらか。どちらでもエラーにしないが、空だけは不可
					t.Fatalf("読みが空に近い: %#v", got)
				}
			default:
				if len(got) != len(tt.want) {
					t.Fatalf("len=%d want=%d got=%#v", len(got), len(tt.want), got)
				}
				for i := range tt.want {
					if got[i].Pause != tt.want[i].Pause {
						t.Fatalf("[%d].Pause=%v want=%v (%#v)", i, got[i].Pause, tt.want[i].Pause, got)
					}
					if !strings.Contains(got[i].Kana, tt.want[i].Kana) {
						t.Fatalf("[%d].Kana=%q に %q が含まれない", i, got[i].Kana, tt.want[i].Kana)
					}
				}
			}
		})
	}
}

func TestBuildAIReading_本日はよろしくお願いします(t *testing.T) {
	got := BuildAIReading("本日はよろしくお願いします。")
	if len(got) == 0 {
		t.Fatal("empty")
	}
	joined := ""
	for _, p := range got {
		joined += p.Kana
	}
	for _, part := range []string{"ホンジツ", "ヨロシク"} {
		if !strings.Contains(joined, part) {
			t.Fatalf("%q が含まれない: %q (%#v)", part, joined, got)
		}
	}
}
